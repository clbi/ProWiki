package security

import (
	"context"
	"encoding/json"
	"strings"
)

type adminAction struct {
	severity Severity
	message  string
}

// Audit actions that change who can do what. Each one recorded in the audit
// log is also written to the security log, in the same transaction.
var adminActions = map[string]adminAction{
	"user.create":                 {SeverityMedium, "User added"},
	"user.disable":                {SeverityMedium, "User deactivated"},
	"user.enable":                 {SeverityMedium, "User reactivated"},
	"user.delete":                 {SeverityHigh, "User removed"},
	"user.role_change":            {SeverityMedium, "Global role changed"},
	"user.password_set":           {SeverityMedium, "Password reset link created"},
	"group.create":                {SeverityLow, "Group created"},
	"group.update":                {SeverityLow, "Group changed"},
	"group.deprovision":           {SeverityMedium, "Group removed"},
	"group.member_add":            {SeverityLow, "Added to group"},
	"group.member_remove":         {SeverityLow, "Removed from group"},
	"group.sync":                  {SeverityInfo, "Group members synced from identity provider"},
	"group_mapping.create":        {SeverityMedium, "Identity provider group mapped to a role"},
	"group_mapping.delete":        {SeverityMedium, "Identity provider group mapping removed"},
	"space.member_set":            {SeverityLow, "Space member added or role changed"},
	"space.member_remove":         {SeverityLow, "Space member removed"},
	"space.deny_add":              {SeverityLow, "Group denied access to space"},
	"space.deny_remove":           {SeverityLow, "Group access denial removed"},
	"space.delete":                {SeverityMedium, "Space deleted"},
	"space.export":                {SeverityLow, "Space exported"},
	"page.restrictions_set":       {SeverityLow, "Page restrictions changed"},
	"item.restrictions_set":       {SeverityLow, "Item restrictions changed"},
	"item_type.restrictions_set":  {SeverityLow, "Field restrictions changed"},
	"api_token.create":            {SeverityMedium, "API token created"},
	"api_token.revoke":            {SeverityLow, "API token revoked"},
	"scim_token.create":           {SeverityHigh, "SCIM provisioning token created"},
	"scim_token.revoke":           {SeverityMedium, "SCIM provisioning token revoked"},
	"oauth.authorize":             {SeverityMedium, "MCP client authorized"},
	"oauth.revoke":                {SeverityLow, "MCP client access revoked"},
	"settings.update":             {SeverityMedium, "Settings changed"},
	"integration.create":          {SeverityMedium, "Integration added"},
	"integration.update":          {SeverityLow, "Integration changed"},
	"integration.delete":          {SeverityLow, "Integration removed"},
	"webhook_subscription.create": {SeverityLow, "Outgoing webhook added"},
	"webhook_subscription.update": {SeverityLow, "Outgoing webhook changed"},
	"webhook_subscription.delete": {SeverityLow, "Outgoing webhook removed"},
	"support_mailbox.create":      {SeverityLow, "Support mailbox added"},
	"support_mailbox.update":      {SeverityLow, "Support mailbox changed"},
	"support_mailbox.delete":      {SeverityLow, "Support mailbox removed"},
	"import.start":                {SeverityLow, "Import started"},
	"storage.migrate":             {SeverityMedium, "Attachments moved to another storage"},
	"backup.start":                {SeverityLow, "Backup started"},
	"backup.succeed":              {SeverityInfo, "Backup finished"},
	"backup.fail":                 {SeverityHigh, "Backup failed"},
	"backup.delete":               {SeverityInfo, "Old backup deleted by retention"},
	"backup.restore":              {SeverityHigh, "Database restored from a backup"},
	"crm.contact.erase":           {SeverityMedium, "Personal data erased from a CRM space"},
}

// IsAdminAction reports whether an audit action goes to the security log.
func IsAdminAction(action string) bool {
	_, ok := adminActions[action]
	return ok
}

// AdminChange is an audit entry passed on to the security log.
type AdminChange struct {
	Action     string
	ObjectType string
	ObjectID   string
	SpaceID    *string
	ActorID    *string
	ActorType  string
	Source     string
	Before     []byte // JSON, may be nil
	After      []byte
}

// LogAdmin writes a security-relevant audit change to the security log. It
// does nothing for other actions. Values are redacted of anything that looks
// like a credential and dropped when large; the audit log keeps them whole.
func LogAdmin(ctx context.Context, db Execer, c AdminChange) error {
	a, ok := adminActions[c.Action]
	if !ok {
		return nil
	}
	sev := a.severity
	if c.ObjectType == "user" && promotesToAdmin(c.Before, c.After) {
		sev = SeverityHigh
	}
	details := map[string]any{"action": c.Action, "objectType": c.ObjectType, "objectId": c.ObjectID}
	if c.SpaceID != nil {
		details["spaceId"] = *c.SpaceID
	}
	if c.Source != "" {
		details["source"] = c.Source
	}
	if v := compact(c.Before); v != nil {
		details["before"] = v
	}
	if v := compact(c.After); v != nil {
		details["after"] = v
	}
	return Log(ctx, db, Event{Category: CategoryAdmin, Event: c.Action, Severity: sev, Message: a.message,
		ActorID: c.ActorID, ActorType: c.ActorType, Details: details})
}

// promotesToAdmin reports whether a user change gives someone the admin or
// superadmin role, whatever else the same change did (such as reactivating
// the user), so the security log never files a promotion as routine. The
// role names are identity.RoleAdmin and RoleSuperadmin, written out
// because identity depends on this package through audit.
func promotesToAdmin(before, after []byte) bool {
	var b, a struct {
		GlobalRole string `json:"globalRole"`
	}
	if json.Unmarshal(after, &a) != nil || (a.GlobalRole != "admin" && a.GlobalRole != "superadmin") {
		return false
	}
	if len(before) > 0 && json.Unmarshal(before, &b) == nil && b.GlobalRole == a.GlobalRole {
		return false
	}
	return true
}

const maxValueBytes = 4 << 10

// compact returns a redacted copy of a JSON value, or nil when it is empty
// or too large to be useful in the log.
func compact(raw []byte) any {
	if len(raw) == 0 || len(raw) > 4*maxValueBytes {
		return nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil || v == nil {
		return nil
	}
	v = redact(v)
	if b, err := json.Marshal(v); err != nil || len(b) > maxValueBytes {
		return map[string]any{"omitted": "too large; see the audit log"}
	}
	return v
}

func redact(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			if sensitiveName(k) && !strings.EqualFold(k, "key") {
				out[k] = "[redacted]"
				continue
			}
			out[k] = redact(e)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = redact(e)
		}
		return out
	}
	return v
}
