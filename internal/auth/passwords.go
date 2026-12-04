package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/argon2"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// Password rules and token lifetimes for local accounts.
const (
	MinPasswordLength = 12
	MaxPasswordLength = 256

	InviteTTL = 7 * 24 * time.Hour
	ResetTTL  = time.Hour

	PurposeInvite = "invite"
	PurposeReset  = "reset"
)

// Argon2id parameters, following the OWASP password storage recommendation.
const (
	argonMemory  = 19 * 1024 // KiB
	argonTime    = 2
	argonThreads = 1
	argonKeyLen  = 32
	argonSaltLen = 16
)

// dummyHash is verified when a sign-in names an unknown user, so the
// response takes as long as for a known one.
var dummyHash = HashPassword(randomToken(24))

// HashPassword returns an Argon2id hash in the PHC string format.
func HashPassword(password string) string {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key))
}

// VerifyPassword reports whether password matches a hash from HashPassword.
func VerifyPassword(hash, password string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	var memory, iterations uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &threads); err != nil {
		return false
	}
	if memory > 256*1024 || iterations > 16 || threads == 0 {
		return false // refuse hashes that would be costly to check
	}
	b64 := base64.RawStdEncoding
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, iterations, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// ValidatePassword checks a new password against the password rules.
func ValidatePassword(password, email string) error {
	n := utf8.RuneCountInString(password)
	switch {
	case n < MinPasswordLength:
		return fmt.Errorf("%w: the password must be at least %d characters", identity.ErrInvalid, MinPasswordLength)
	case n > MaxPasswordLength:
		return fmt.Errorf("%w: the password must be at most %d characters", identity.ErrInvalid, MaxPasswordLength)
	case strings.EqualFold(strings.TrimSpace(password), strings.TrimSpace(email)):
		return fmt.Errorf("%w: the password must not be your email address", identity.ErrInvalid)
	case strings.TrimSpace(password) == "":
		return fmt.Errorf("%w: the password must not be blank", identity.ErrInvalid)
	}
	return nil
}

// ErrTokenInvalid is returned for a password link that is unknown, used or expired.
var ErrTokenInvalid = errors.New("this link is invalid or has expired")

// CreatePasswordToken makes a one-time link token that lets the user set a
// password. Earlier unused tokens for the user stop working.
func CreatePasswordToken(ctx context.Context, db identity.DB, userID, purpose string, createdBy *string) (string, error) {
	ttl := ResetTTL
	if purpose == PurposeInvite {
		ttl = InviteTTL
	}
	return createPasswordToken(ctx, db, userID, purpose, ttl, createdBy)
}

func createPasswordToken(ctx context.Context, db identity.DB, userID, purpose string, ttl time.Duration, createdBy *string) (string, error) {
	if _, err := db.Exec(ctx, `UPDATE password_tokens SET used_at = now() WHERE user_id = $1 AND used_at IS NULL`, userID); err != nil {
		return "", fmt.Errorf("expire password tokens: %w", err)
	}
	token := randomToken(32)
	_, err := db.Exec(ctx, `
		INSERT INTO password_tokens (token_hash, user_id, purpose, expires_at, created_by)
		VALUES ($1, $2, $3, now() + $4::interval, $5)`, hashToken(token), userID, purpose, ttl.String(), createdBy)
	if err != nil {
		return "", fmt.Errorf("create password token: %w", err)
	}
	return token, nil
}

// PasswordToken describes a valid password link.
type PasswordToken struct {
	User    identity.User
	Purpose string
}

// LookupPasswordToken returns the user and purpose of an unused, unexpired token.
func LookupPasswordToken(ctx context.Context, db identity.DB, token string) (PasswordToken, error) {
	var t PasswordToken
	var userID string
	err := db.QueryRow(ctx, `
		SELECT user_id, purpose FROM password_tokens
		WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()`, hashToken(token)).Scan(&userID, &t.Purpose)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrTokenInvalid
	}
	if err != nil {
		return t, err
	}
	t.User, err = activeUser(ctx, db, userID)
	if errors.Is(err, ErrUnauthenticated) {
		return t, ErrTokenInvalid
	}
	return t, err
}

// SetPasswordWithToken uses a password link: it sets the password, marks the
// token used and ends the user's sessions. Call it in a transaction.
func SetPasswordWithToken(ctx context.Context, db identity.DB, token, password string) (identity.User, error) {
	t, err := LookupPasswordToken(ctx, db, token)
	if err != nil {
		return identity.User{}, err
	}
	if err := ValidatePassword(password, t.User.Email); err != nil {
		return identity.User{}, err
	}
	if _, err := db.Exec(ctx, `UPDATE password_tokens SET used_at = now() WHERE token_hash = $1`, hashToken(token)); err != nil {
		return identity.User{}, err
	}
	actorCtx := audit.WithActor(ctx, audit.Actor{ID: &t.User.ID, Type: audit.ActorUser, Source: audit.SourceUI})
	if err := storePassword(actorCtx, db, t.User.ID, password, t.Purpose); err != nil {
		return identity.User{}, err
	}
	if _, err := db.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, t.User.ID); err != nil {
		return identity.User{}, err
	}
	return t.User, nil
}

// ChangePassword replaces the user's password after checking the current one
// and ends the user's other sessions. Users without a password sign in
// through an identity provider and cannot add one here, so the provider's
// policies (such as MFA) stay in force; an admin can send them an invite.
func ChangePassword(ctx context.Context, db identity.DB, u identity.User, current, password, keepSession string) error {
	hash, err := passwordHash(ctx, db, u.ID)
	if err != nil {
		return err
	}
	if hash == "" {
		return fmt.Errorf("%w: your account has no password; you sign in through your identity provider", identity.ErrInvalid)
	}
	if !VerifyPassword(hash, current) {
		return fmt.Errorf("%w: the current password is wrong", identity.ErrInvalid)
	}
	if err := ValidatePassword(password, u.Email); err != nil {
		return err
	}
	if err := storePassword(ctx, db, u.ID, password, "change"); err != nil {
		return err
	}
	_, err = db.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1 AND token_hash <> $2`, u.ID, hashToken(keepSession))
	return err
}

func storePassword(ctx context.Context, db identity.DB, userID, password, reason string) error {
	_, err := db.Exec(ctx, `UPDATE users SET password_hash = $2, password_changed_at = now(), updated_at = now() WHERE id = $1`,
		userID, HashPassword(password))
	if err != nil {
		return fmt.Errorf("store password: %w", err)
	}
	return audit.Record(ctx, db, audit.Entry{Action: "user.password_set", ObjectType: "user", ObjectID: userID,
		Metadata: map[string]any{"reason": reason}})
}

func passwordHash(ctx context.Context, db identity.DB, userID string) (string, error) {
	var hash *string
	if err := db.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, userID).Scan(&hash); err != nil {
		return "", err
	}
	if hash == nil {
		return "", nil
	}
	return *hash, nil
}

// HasPassword reports whether the user can sign in with a password.
func HasPassword(ctx context.Context, db identity.DB, userID string) (bool, error) {
	h, err := passwordHash(ctx, db, userID)
	return h != "", err
}

// ErrInvalidCredentials is returned for a wrong email or password.
var ErrInvalidCredentials = errors.New("wrong email or password")

// CheckPassword returns the active user with this email and password. It
// takes about as long whether or not the user exists.
func CheckPassword(ctx context.Context, db identity.DB, email, password string) (identity.User, error) {
	var userID string
	var hash *string
	err := db.QueryRow(ctx, `SELECT id, password_hash FROM users WHERE lower(email) = lower($1)`, strings.TrimSpace(email)).Scan(&userID, &hash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return identity.User{}, err
	}
	if hash == nil {
		VerifyPassword(dummyHash, password)
		return identity.User{}, ErrInvalidCredentials
	}
	if !VerifyPassword(*hash, password) {
		return identity.User{}, ErrInvalidCredentials
	}
	u, err := identity.GetUser(ctx, db, userID)
	if err != nil {
		return identity.User{}, err
	}
	if u.Status != "active" {
		return identity.User{}, identity.ErrDisabled
	}
	return u, nil
}

// Sign-in rate limits: failures per key in a sliding window.
const (
	failureWindow   = 15 * time.Minute
	maxEmailFailure = 10
	maxIPFailure    = 50
)

// ErrRateLimited is returned when too many sign-ins failed recently.
var ErrRateLimited = errors.New("too many failed attempts; try again later")

func checkRateLimit(ctx context.Context, db identity.DB, email, ip string) error {
	var byEmail, byIP int
	err := db.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE key = $1), count(*) FILTER (WHERE key = $2)
		FROM login_failures WHERE key IN ($1, $2) AND at > now() - $3::interval`,
		"email:"+strings.ToLower(strings.TrimSpace(email)), "ip:"+ip, failureWindow.String()).Scan(&byEmail, &byIP)
	if err != nil {
		return err
	}
	if byEmail >= maxEmailFailure || byIP >= maxIPFailure {
		return ErrRateLimited
	}
	return nil
}

func recordFailure(ctx context.Context, db identity.DB, keys ...string) error {
	_, err := db.Exec(ctx, `INSERT INTO login_failures (key) SELECT unnest($1::text[])`, keys)
	return err
}

func clearFailures(ctx context.Context, db identity.DB, email string) error {
	_, err := db.Exec(ctx, `DELETE FROM login_failures WHERE key = $1`, "email:"+strings.ToLower(strings.TrimSpace(email)))
	return err
}

// PasswordEmail returns the subject and body of an invite or reset email.
func PasswordEmail(purpose, link string) (string, string) {
	if purpose == PurposeInvite {
		return "You are invited to ProWiki",
			"You have been invited to ProWiki.\n\nOpen this link to choose a password and sign in:\n\n" + link +
				"\n\nThe link works once and expires in 7 days.\n"
	}
	return "Reset your ProWiki password",
		"Someone asked to reset the password for your ProWiki account.\n\nOpen this link to choose a new password:\n\n" + link +
			"\n\nThe link works once and expires in 1 hour. If you did not ask for this, you can ignore this email.\n"
}

// PasswordLink returns the page where a password token is used.
func PasswordLink(baseURL, token string) string {
	return strings.TrimRight(baseURL, "/") + "/set-password?token=" + token
}
