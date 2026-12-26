package server

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/testdb"
)

type pollOut struct {
	ID, Code, State, SpaceKey string
	Participants              int
	CanEdit                   bool
	CreatedBy                 *struct{ ID string }
	Questions                 []struct {
		ID, Type, Prompt          string
		Current, Revealed, Voting bool
		Votes                     int
		Options                   []struct{ ID, Text string }
		MyAnswer                  *struct{ Likelihood int }
		Risk                      *struct {
			Key               string
			AppliedLikelihood *int
		}
		Results *struct {
			Options []struct {
				ID    string
				Votes int
			}
			Risk   *struct{ Likelihood, Impact int }
			Texts  []string
			Voters []struct{ User struct{ DisplayName string } }
		}
	}
}

func TestPolls(t *testing.T) {
	pool := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, DefaultRole: "member", BootstrapAdminEmail: "admin@example.com"}
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: auth.NewService(cfg, pool, log), Frontend: http.NotFoundHandler(), Version: "test",
		MembersCanCreateSpaces: true, BaseURL: cfg.BaseURL})
	admin, editor, voter, outsider := devLogin(t, h, "admin@example.com"), devLogin(t, h, "editor@example.com"), devLogin(t, h, "voter@example.com"), devLogin(t, h, "outsider@example.com")
	member := func(space string, c *apiClient, role string) {
		t.Helper()
		var me struct{ User struct{ ID string } }
		c.do("GET", "/api/v1/me", "", &me)
		if code := admin.do("PUT", "/api/v1/spaces/"+space+"/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"`+role+`"}`, nil); code >= 300 {
			t.Fatalf("member: %d", code)
		}
	}
	want := func(what string, got, code int) {
		t.Helper()
		if got != code {
			t.Fatalf("%s: got %d, want %d", what, got, code)
		}
	}
	want("polls space", admin.do("POST", "/api/v1/spaces", `{"key":"VOTE","name":"Votes","type":"polls"}`, nil), 201)
	want("isms space", admin.do("POST", "/api/v1/spaces", `{"key":"ISMS","name":"ISMS","type":"management-system"}`, nil), 201)
	member("VOTE", editor, "editor")
	member("VOTE", voter, "viewer")
	member("ISMS", editor, "viewer")
	var risk struct{ Key string }
	want("risk", admin.do("POST", "/api/v1/spaces/ISMS/items", `{"type":"risk","title":"Ransomware"}`, &risk), 201)

	var p pollOut
	want("viewer creates", voter.do("POST", "/api/v1/spaces/VOTE/polls", `{"title":"x"}`, nil), 403)
	want("create", editor.do("POST", "/api/v1/spaces/VOTE/polls", `{"title":"Workshop"}`, &p), 201)
	url, join := "/api/v1/polls/"+p.ID, "/api/v1/poll-codes/"+p.Code
	want("start without questions", editor.do("PUT", url+"/state", `{"state":"open"}`, nil), 400)
	want("add questions", editor.do("POST", url+"/questions", `{"questions":[
		{"type":"choice","prompt":"Lunch?","options":[{"id":"","text":"Pizza"},{"id":"","text":"Sushi"},{"id":"","text":" "}]},
		{"type":"risk","prompt":"","risk":"`+risk.Key+`"},
		{"type":"text","prompt":"Anything else?"}]}`, &p), 200)
	if len(p.Questions) != 3 || len(p.Questions[0].Options) != 2 || p.Questions[1].Prompt != "Ransomware" || p.Questions[1].Risk.Key != risk.Key {
		t.Fatalf("questions %+v", p.Questions)
	}
	lunch, ransom, other := p.Questions[0], p.Questions[1].ID, p.Questions[2].ID
	pizza := `{"options":["` + lunch.Options[0].ID + `"]}`

	// A draft is hidden from viewers, who can wait for it with the code.
	want("viewer opens draft", voter.do("GET", url, "", nil), 404)
	var v pollOut
	want("viewer joins draft", voter.do("GET", join, "", &v), 200)
	if v.State != "draft" || len(v.Questions) != 0 {
		t.Fatalf("draft for participant %+v", v)
	}
	want("vote on draft", voter.do("PUT", join+"/votes/"+lunch.ID, pizza, nil), 409)

	want("start", editor.do("PUT", url+"/state", `{"state":"open"}`, &p), 200)
	v = pollOut{}
	want("vote", voter.do("PUT", join+"/votes/"+lunch.ID, pizza, &v), 200)
	if len(v.Questions) != 1 || !v.Questions[0].Voting || v.Questions[0].Votes != 1 || v.Questions[0].Results != nil || v.CanEdit {
		t.Fatalf("participant view %+v", v)
	}
	want("bad answer", voter.do("PUT", join+"/votes/"+lunch.ID, `{"options":["nope"]}`, nil), 400)
	want("not the current question", voter.do("PUT", join+"/votes/"+ransom, `{"likelihood":3,"impact":3}`, nil), 409)
	want("change after answers", editor.do("PUT", url+"/questions/"+lunch.ID, `{"type":"choice","prompt":"Lunch?","maxChoices":1,"options":[{"id":"","text":"A"},{"id":"","text":"B"}]}`, nil), 400)
	want("name voters after answers", editor.do("PATCH", url, `{"anonymous":false}`, nil), 400)

	// Showing the results stops the voting; the poll is anonymous.
	want("viewer reveals", voter.do("PUT", url+"/questions/"+lunch.ID+"/revealed", `{"revealed":true}`, nil), 403)
	p = pollOut{}
	want("reveal", editor.do("PUT", url+"/questions/"+lunch.ID+"/revealed", `{"revealed":true}`, &p), 200)
	if r := p.Questions[0].Results; r == nil || r.Options[0].Votes != 1 || len(r.Voters) != 0 {
		t.Fatalf("results %+v", r)
	}
	want("vote after reveal", voter.do("PUT", join+"/votes/"+lunch.ID, pizza, nil), 409)
	v = pollOut{}
	voter.do("GET", join, "", &v)
	if v.Questions[0].Results == nil {
		t.Fatal("participant does not see shown results")
	}

	// Scoring a risk together. The voter cannot see the risk itself.
	want("next", editor.do("POST", url+"/questions/"+ransom+"/show", "", nil), 200)
	for c, l := range map[*apiClient]int{admin: 4, editor: 4, voter: 2} {
		v = pollOut{}
		want("score", c.do("PUT", join+"/votes/"+ransom, fmt.Sprintf(`{"likelihood":%d,"impact":5}`, l), &v), 200)
	}
	v = pollOut{}
	voter.do("GET", join, "", &v)
	if v.Questions[0].Risk.Key != "" || v.Questions[0].MyAnswer == nil || v.Questions[0].MyAnswer.Likelihood != 2 {
		t.Fatalf("risk question for voter %+v", v.Questions[0])
	}
	p = pollOut{}
	editor.do("GET", url, "", &p)
	if r := p.Questions[1].Results.Risk; r == nil || r.Likelihood != 4 || r.Impact != 5 {
		t.Fatalf("risk result %+v", r)
	}
	// Running the poll is not enough to change the risk.
	want("apply without edit right on the risk", editor.do("POST", url+"/questions/"+ransom+"/apply", `{"likelihood":4,"impact":5}`, nil), 403)
	member("ISMS", editor, "editor")
	p = pollOut{}
	want("apply off the matrix", editor.do("POST", url+"/questions/"+ransom+"/apply", `{"likelihood":9,"impact":5}`, nil), 400)
	want("apply", editor.do("POST", url+"/questions/"+ransom+"/apply", `{"likelihood":4,"impact":5}`, &p), 200)
	if a := p.Questions[1].Risk.AppliedLikelihood; a == nil || *a != 4 {
		t.Fatalf("applied %+v", p.Questions[1].Risk)
	}
	var saved struct {
		InherentScore, ResidualScore *int
	}
	admin.do("GET", "/api/v1/items/"+risk.Key+"/risk", "", &saved)
	if saved.InherentScore == nil || *saved.InherentScore != 20 || saved.ResidualScore != nil {
		t.Fatalf("risk %+v", saved)
	}

	// The code works for others only when the poll is open to them.
	want("outsider joins", outsider.do("GET", join, "", nil), 404)
	want("open to signed-in", editor.do("PATCH", url, `{"access":"signed_in"}`, nil), 200)
	v = pollOut{}
	want("outsider joins", outsider.do("GET", join, "", &v), 200)
	if v.SpaceKey != "" || v.CreatedBy != nil {
		t.Fatalf("outsider learns about the space: %+v", v)
	}
	want("outsider votes", outsider.do("PUT", join+"/votes/"+ransom, `{"likelihood":1,"impact":1}`, nil), 200)
	want("outsider opens the poll", outsider.do("GET", url, "", nil), 404)

	// At their own pace, every question is open at once.
	want("self-paced", editor.do("PATCH", url, `{"pace":"self"}`, nil), 200)
	want("text", voter.do("PUT", join+"/votes/"+other, `{"text":"Thanks"}`, nil), 200)
	want("reorder incompletely", editor.do("PUT", url+"/question-order", `{"questions":["`+other+`"]}`, nil), 400)
	want("reorder", editor.do("PUT", url+"/question-order", `{"questions":["`+other+`","`+lunch.ID+`","`+ransom+`"]}`, nil), 200)

	want("close", editor.do("PUT", url+"/state", `{"state":"closed"}`, nil), 200)
	want("vote after close", voter.do("PUT", join+"/votes/"+other, `{"text":"Late"}`, nil), 409)
	v = pollOut{}
	voter.do("GET", join, "", &v)
	if len(v.Questions) != 3 || v.Questions[0].ID != other || v.Questions[0].Results == nil || v.Questions[0].Results.Texts[0] != "Thanks" {
		t.Fatalf("closed poll %+v", v)
	}

	// Votes leave no trace of who voted in the audit log.
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE action LIKE 'poll%vote%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("votes audited: %d %v", n, err)
	}

	want("reset", editor.do("DELETE", url+"/questions/"+other+"/votes", "", nil), 200)
	want("delete question", editor.do("DELETE", url+"/questions/"+other, "", nil), 200)

	// In a named poll editors, and only they, see who answered what.
	want("named poll", editor.do("POST", "/api/v1/spaces/VOTE/polls", `{"title":"Named","anonymous":false}`, &p), 201)
	url, join = "/api/v1/polls/"+p.ID, "/api/v1/poll-codes/"+p.Code
	editor.do("POST", url+"/questions", `{"questions":[{"type":"text","prompt":"?"}]}`, &p)
	editor.do("PUT", url+"/state", `{"state":"open"}`, nil)
	want("vote", voter.do("PUT", join+"/votes/"+p.Questions[0].ID, `{"text":"Me"}`, nil), 200)
	p, v = pollOut{}, pollOut{}
	editor.do("PUT", url+"/state", `{"state":"closed"}`, &p)
	voter.do("GET", url, "", &v)
	if len(p.Questions[0].Results.Voters) != 1 || len(v.Questions[0].Results.Voters) != 0 {
		t.Fatalf("voters: editor %+v, viewer %+v", p.Questions[0].Results.Voters, v.Questions[0].Results.Voters)
	}

	// An archived space is read-only, votes included.
	editor.do("PUT", url+"/state", `{"state":"open"}`, nil)
	want("archive", admin.do("POST", "/api/v1/spaces/VOTE/archive", "", nil), 200)
	want("vote in archived space", voter.do("PUT", join+"/votes/"+p.Questions[0].ID, `{"text":"Again"}`, nil), 409)
	want("edit in archived space", editor.do("PATCH", url, `{"title":"x"}`, nil), 403)
}
