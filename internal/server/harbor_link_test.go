package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AutumnsGrove/sepia/internal/domain"
	"github.com/AutumnsGrove/sepia/internal/providers"
	"github.com/AutumnsGrove/sepia/internal/session"
	"github.com/AutumnsGrove/sepia/internal/world"
)

// harborRequest sends one REST request to the rig's real service with the rig's Host and an allowed Origin.
func harborRequest(t *testing.T, rig *socketRig, method, target string, body any, origin string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequestWithContext(context.Background(), method, target, reader)
	req.Host = rig.host
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin == "" {
		origin = "http://" + rig.host
	}
	if origin != "none" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	rig.inner.routes().ServeHTTP(rec, req)
	return rec
}

func createSeededSession(t *testing.T, rig *socketRig, seed map[string]any) wireSession {
	t.Helper()
	rec := harborRequest(t, rig, http.MethodPost, "/api/sessions", map[string]any{"kind": "entry", "seed": seed}, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create seeded session = %d: %s", rec.Code, rec.Body)
	}
	var sess wireSession
	decode(t, rec, &sess)
	return sess
}

type draftEvent struct {
	Version int `json:"version"`
	Draft   struct {
		Work struct {
			ID              string `json:"id"`
			Medium          string `json:"medium"`
			Title           string `json:"title"`
			Year            int    `json:"year"`
			Verified        bool   `json:"verified"`
			PrimaryProvider string `json:"primary_provider"`
			PrimaryID       string `json:"primary_id"`
		} `json:"work"`
		Blocks struct {
			Work string `json:"work"`
		} `json:"blocks"`
		Unverified []wireUnverified `json:"unverified"`
	} `json:"draft"`
}

func readDraftEvent(t *testing.T, ev event) draftEvent {
	t.Helper()
	var out draftEvent
	if err := json.Unmarshal(ev.Data, &out); err != nil {
		t.Fatalf("draft_snapshot: %v: %s", err, ev.Data)
	}
	return out
}

// Happy: a Harbor website seed opens as an unverified work whose identity is the canonical page URL; her Accept
// tap makes the proposed fields canonical, the confirm stores the ref, and a read from the Harbor origin finds the
// saved review with the CORS header. A delete hides it again.
func TestSeededWebsiteFromHarborToSavedAndReadBack(t *testing.T) {
	rig := newFlowRig(t)
	defer rig.close()
	rig.inner.cfg.ReadOrigins = []string{harborOrigin}
	ctx := context.Background()
	const ref = "harbor:550e8400-e29b-41d4-a716-446655440000"
	sess := createSeededSession(t, rig, map[string]any{
		"medium": "website", "title": "The Lantern Keeper", "creator": "A. Person", "year": 2026,
		"url": "HTTPS://Example.com/page?utm_source=news&b=2#top", "ref": ref,
	})

	client := rig.dial(sess.ID, 0, "http://"+rig.host)
	client.expect("hello")
	snapshot := readDraftEvent(t, client.expect("draft_snapshot"))
	if snapshot.Draft.Work.Medium != "website" || snapshot.Draft.Work.Verified {
		t.Fatalf("work = %+v, want an unverified website", snapshot.Draft.Work)
	}
	if snapshot.Draft.Work.PrimaryProvider != providers.ProviderURL ||
		snapshot.Draft.Work.PrimaryID != "https://example.com/page?b=2" {
		t.Errorf("identity = %q|%q, want url|canonical page URL",
			snapshot.Draft.Work.PrimaryProvider, snapshot.Draft.Work.PrimaryID)
	}
	if snapshot.Draft.Work.Title != "The Lantern Keeper" || snapshot.Draft.Work.Year != 2026 {
		t.Errorf("proposed work = %+v", snapshot.Draft.Work)
	}
	if snapshot.Draft.Blocks.Work != "unverified" || len(snapshot.Draft.Unverified) != 1 {
		t.Fatalf("blocks = %+v, unverified = %+v, want one proposed field on the page", snapshot.Draft.Blocks, snapshot.Draft.Unverified)
	}
	if snapshot.Draft.Unverified[0].SourceURL != "https://example.com/page?b=2" {
		t.Errorf("source url = %q, want the page", snapshot.Draft.Unverified[0].SourceURL)
	}
	// The seed is not one of her messages.
	messages, err := rig.engine.UserMessages(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 0 {
		t.Errorf("her messages = %v, want none from the seed", messages)
	}

	// Her Accept tap accepts the proposed field.
	client.sendJSON(map[string]any{
		"type": "accept_unverified", "client_msg_id": "a1",
		"data": map[string]any{"base_version": snapshot.Version, "all": true},
	})
	accepted := client.expect("draft_snapshot")
	if got := readDraftEvent(t, accepted); got.Draft.Blocks.Work != "accepted" || len(got.Draft.Unverified) != 0 {
		t.Errorf("after accept: blocks=%s unverified=%+v", got.Draft.Blocks.Work, got.Draft.Unverified)
	}

	// She rates and confirms; the ref travels with the draft.
	editing, err := rig.engine.Draft(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if editing.Entry.ExternalRef != ref {
		t.Fatalf("draft external_ref = %q, want %q", editing.Entry.ExternalRef, ref)
	}
	edited, err := rig.engine.EditDraft(ctx, sess.ID, session.Edit{
		BaseVersion: editing.Version,
		Set: map[string]json.RawMessage{
			"rating": json.RawMessage("18"),
			"body":   json.RawMessage(`"clear and careful"`),
		},
		ClientMsgID: "e1",
	})
	if err != nil {
		t.Fatalf("EditDraft: %v", err)
	}
	saved, _, _, err := rig.engine.Confirm(ctx, sess.ID, session.ConfirmRequest{BaseVersion: edited.Version})
	if err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if saved.ExternalRef != ref {
		t.Fatalf("saved external_ref = %q, want %q", saved.ExternalRef, ref)
	}

	// Harbor reads the review from its own page: the ref lookup finds it with the CORS header.
	found := harborRequest(t, rig, http.MethodGet, "/api/entries?external_ref="+ref, nil, harborOrigin)
	if found.Code != http.StatusOK {
		t.Fatalf("ref lookup = %d: %s", found.Code, found.Body)
	}
	if got := found.Header().Get("Access-Control-Allow-Origin"); got != harborOrigin {
		t.Errorf("Access-Control-Allow-Origin = %q, want Harbor", got)
	}
	if !strings.Contains(found.Header().Get("Vary"), "Origin") {
		t.Errorf("Vary = %q, want Origin", found.Header().Get("Vary"))
	}
	var page struct {
		Items []wireEntry `json:"items"`
		Total int         `json:"total"`
	}
	decode(t, found, &page)
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != saved.ID {
		t.Fatalf("ref lookup items = %+v total %d", page.Items, page.Total)
	}
	if page.Items[0].ExternalRef != ref {
		t.Errorf("entry external_ref = %q, want %q", page.Items[0].ExternalRef, ref)
	}
	validateSchema(t, openAPISchemas(t), "Entry", page.Items[0])

	// Sad: a deleted entry is hidden from the ref lookup.
	del := harborRequest(t, rig, http.MethodPost, "/api/entries/"+saved.ID+"/delete", nil, "")
	if del.Code != http.StatusNoContent {
		t.Fatalf("delete = %d: %s", del.Code, del.Body)
	}
	after := harborRequest(t, rig, http.MethodGet, "/api/entries?external_ref="+ref, nil, harborOrigin)
	decode(t, after, &page)
	if page.Total != 0 || len(page.Items) != 0 {
		t.Errorf("a deleted entry is still found by ref: %+v", page)
	}
}

// Happy: a book seed pre-fills the normal lookup, she picks a candidate, saves, and the ref lookup finds the
// entry; an edit keeps the ref and its revision snapshot.
func TestSeededBookLookupPickSaveAndEdit(t *testing.T) {
	rig := newFlowRig(t)
	defer rig.close()
	ctx := context.Background()
	const ref = "harbor:book-1"
	sess := createSeededSession(t, rig, map[string]any{
		"medium": "book", "title": "The Lantern Keeper", "creator": "Ada Voss", "year": 1999, "ref": ref,
	})

	client := rig.dial(sess.ID, 0, "http://"+rig.host)
	client.expect("hello")
	// The seeded step runs the normal lookup and asks which work she meant.
	asked := client.expect("interaction_request")
	var question struct {
		InteractionID string `json:"interaction_id"`
		Kind          string `json:"kind"`
		Payload       struct {
			Candidates []struct {
				ID string `json:"id"`
			} `json:"candidates"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(asked.Data, &question); err != nil {
		t.Fatal(err)
	}
	if question.Kind != "choose_candidate" || len(question.Payload.Candidates) == 0 {
		t.Fatalf("question = %s", asked.Data)
	}
	client.sendJSON(map[string]any{
		"type": "interaction_response", "client_msg_id": "pick1",
		"data": map[string]any{
			"interaction_id": question.InteractionID,
			"value":          map[string]any{"value": question.Payload.Candidates[0].ID},
		},
	})
	client.expect("ack")
	snapshot := readDraftEvent(t, client.expect("draft_snapshot"))
	if snapshot.Draft.Work.Title != "The Lantern Keeper" {
		t.Fatalf("work = %+v", snapshot.Draft.Work)
	}
	draft, err := rig.engine.Draft(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Entry.ExternalRef != ref {
		t.Fatalf("draft ref = %q, want %q", draft.Entry.ExternalRef, ref)
	}
	edited, err := rig.engine.EditDraft(ctx, sess.ID, session.Edit{
		BaseVersion: draft.Version,
		Set: map[string]json.RawMessage{
			"rating": json.RawMessage("18"),
			"body":   json.RawMessage(`"quiet and exact"`),
		},
		ClientMsgID: "e1",
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, _, _, err := rig.engine.Confirm(ctx, sess.ID, session.ConfirmRequest{BaseVersion: edited.Version})
	if err != nil {
		t.Fatal(err)
	}
	if saved.ExternalRef != ref {
		t.Fatalf("saved ref = %q, want %q", saved.ExternalRef, ref)
	}

	// An edit goes through a revision; the ref stays on the row and on the revision snapshot.
	editSess, err := rig.engine.CreateEntry(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := rig.engine.StartRevision(ctx, editSess.ID, saved)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := rig.engine.EditDraft(ctx, editSess.ID, session.Edit{
		BaseVersion: rev.Version, Set: map[string]json.RawMessage{"rating": json.RawMessage("20")}, ClientMsgID: "e2",
	})
	if err != nil {
		t.Fatal(err)
	}
	resaved, _, _, err := rig.engine.Confirm(ctx, editSess.ID, session.ConfirmRequest{BaseVersion: changed.Version})
	if err != nil {
		t.Fatal(err)
	}
	if resaved.ExternalRef != ref {
		t.Errorf("edited entry ref = %q, want %q", resaved.ExternalRef, ref)
	}
	revisions, err := rig.db.Revisions(ctx, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(revisions) != 1 || revisions[0].Snapshot.ExternalRef != ref {
		t.Errorf("revisions = %+v, want one snapshot keeping the ref", revisions)
	}
	total, err := rig.engine.LibraryCount(ctx, domain.LibraryQuery{ExternalRef: ref})
	if err != nil || total != 1 {
		t.Errorf("ref lookup total = %d, %v; want 1", total, err)
	}
}

// Bad: every malformed seed is refused with a stable code and no session starts, and a malformed ref filter is a
// 400 rather than an empty list.
func TestBadSeedsAndBadRefFiltersAreRefused(t *testing.T) {
	rig := newFlowRig(t)
	defer rig.close()
	ctx := context.Background()
	before, err := rig.engine.Sessions(ctx, "", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]map[string]any{
		"unknown seed field":    {"medium": "book", "title": "Dune", "note": "a review"},
		"review text field":     {"medium": "book", "title": "Dune", "body": "I loved it"},
		"oversized title":       {"medium": "book", "title": strings.Repeat("a", 301)},
		"oversized url":         {"medium": "book", "url": "https://example.com/" + strings.Repeat("a", 2048)},
		"bad year":              {"medium": "book", "year": 10000},
		"negative year":         {"medium": "book", "year": -1},
		"non-http page url":     {"medium": "book", "url": "ftp://example.com/book"},
		"cover not https":       {"medium": "website", "url": "https://example.com", "cover_url": "http://example.com/og.png"},
		"ref without namespace": {"medium": "book", "ref": "item-1"},
		"website without url":   {"medium": "website", "title": "The Lantern Keeper"},
		"unknown medium":        {"medium": "scroll"},
	}
	for name, seed := range cases {
		t.Run(name, func(t *testing.T) {
			rec := harborRequest(t, rig, http.MethodPost, "/api/sessions", map[string]any{"kind": "entry", "seed": seed}, "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body)
			}
			var env envelope
			decode(t, rec, &env)
			if env.Code != "invalid_value" {
				t.Errorf("code = %q, want invalid_value", env.Code)
			}
		})
	}
	// A seed on a chat session is refused too.
	rec := harborRequest(t, rig, http.MethodPost, "/api/sessions", map[string]any{
		"kind": "general", "seed": map[string]any{"medium": "book", "title": "Dune"},
	}, "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("chat with a seed = %d, want 400", rec.Code)
	}
	after, err := rig.engine.Sessions(ctx, "", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("sessions grew from %d to %d after refused seeds", len(before), len(after))
	}
	for _, bad := range []string{"notaref", "harbor:", "Harbor:item-1", "harbor:item/1"} {
		rec := harborRequest(t, rig, http.MethodGet, "/api/entries?external_ref="+bad, nil, "")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("external_ref=%q status = %d, want 400", bad, rec.Code)
		}
	}
}

// Sad: a discarded seeded session leaves no saved entry and the ref lookup is empty; a provider outage on a seeded
// book still opens the normal lookup_failed card; a reconnect never applies the seed twice.
func TestSeededSessionSadRoutes(t *testing.T) {
	t.Run("discarded session leaves nothing", func(t *testing.T) {
		rig := newFlowRig(t)
		defer rig.close()
		ctx := context.Background()
		const ref = "harbor:discard-1"
		sess := createSeededSession(t, rig, map[string]any{
			"medium": "website", "title": "The Lantern Keeper", "url": "https://example.com/a", "ref": ref,
		})
		client := rig.dial(sess.ID, 0, "http://"+rig.host)
		client.expect("hello")
		client.expect("draft_snapshot")
		client.sendJSON(map[string]any{"type": "discard", "client_msg_id": "d1", "data": map[string]any{}})
		client.expectBoth("ack", "discarded")
		total, err := rig.engine.LibraryCount(ctx, domain.LibraryQuery{ExternalRef: ref})
		if err != nil {
			t.Fatal(err)
		}
		if total != 0 {
			t.Fatalf("a discarded seeded session left %d saved entries", total)
		}
	})

	t.Run("provider outage shows the failure card", func(t *testing.T) {
		rig := newFlowRig(t)
		defer rig.close()
		rig.ol.SetFault("/search.json", world.FaultError)
		const ref = "harbor:outage-1"
		sess := createSeededSession(t, rig, map[string]any{
			"medium": "book", "title": "The Lantern Keeper", "creator": "Ada Voss", "year": 1999, "ref": ref,
		})
		client := rig.dial(sess.ID, 0, "http://"+rig.host)
		client.expect("hello")
		asked := client.expect("interaction_request")
		var question struct {
			InteractionID string `json:"interaction_id"`
			Kind          string `json:"kind"`
			Payload       struct {
				Service string `json:"service"`
				Reason  string `json:"reason"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(asked.Data, &question); err != nil {
			t.Fatal(err)
		}
		if question.Kind != "lookup_failed" || question.Payload.Service == "" || question.Payload.Reason == "" {
			t.Fatalf("question = %s, want the normal lookup_failed card", asked.Data)
		}
		client.sendJSON(map[string]any{
			"type": "interaction_response", "client_msg_id": "i1",
			"data": map[string]any{
				"interaction_id": question.InteractionID,
				"value":          map[string]any{"value": "log_without_details"},
			},
		})
		client.expect("ack")
		client.expect("draft_snapshot")
		draft, err := rig.engine.Draft(context.Background(), sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if draft.Entry.ExternalRef != ref {
			t.Errorf("manual draft ref = %q, want %q", draft.Entry.ExternalRef, ref)
		}
	})

	t.Run("reconnect never applies the seed twice", func(t *testing.T) {
		rig := newFlowRig(t)
		defer rig.close()
		ctx := context.Background()
		sess := createSeededSession(t, rig, map[string]any{
			"medium": "website", "title": "The Lantern Keeper", "url": "https://example.com/once", "ref": "harbor:once-1",
		})
		first := rig.dial(sess.ID, 0, "http://"+rig.host)
		first.expect("hello")
		snapshot := readDraftEvent(t, first.expect("draft_snapshot"))
		head, err := rig.engine.HeadSequence(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		second := rig.dial(sess.ID, head, "http://"+rig.host)
		second.expect("hello")
		// Nothing new should be applied for the second socket.
		if ev, ok := second.nextWithin(250 * time.Millisecond); ok && ev.Type == "draft_snapshot" {
			t.Fatalf("a reconnect applied the seed again: %s", ev.Data)
		}
		after, err := rig.engine.HeadSequence(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if after != head {
			t.Errorf("head_seq moved from %d to %d on a reconnect", head, after)
		}
		entries, err := rig.db.EntriesOnWork(ctx, snapshot.Draft.Work.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 {
			t.Errorf("a reconnect produced %d cards on the work, want 1", len(entries))
		}
		work, err := rig.db.Work(ctx, snapshot.Draft.Work.ID)
		if err != nil {
			t.Fatal(err)
		}
		if work.PrimaryID != "https://example.com/once" {
			t.Errorf("work identity = %q", work.PrimaryID)
		}
		stored, err := rig.engine.Session(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !stored.Seed.Applied {
			t.Error("the seed is not marked applied after it ran")
		}
	})
}
