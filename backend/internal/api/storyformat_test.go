package api

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/rahul/indifferent/backend/internal/stockmedia"
	"github.com/rahul/indifferent/backend/internal/storyplan"
)

const spDialogue = "Sam: Are you awake? I heard something downstairs.\nRiya: It is three in the morning. Go back to sleep."

// fakeFormats is a StoryFormatPlanner whose result the test controls.
type fakeFormats struct {
	mu     sync.Mutex
	res    storyplan.Result
	err    error
	inputs []storyplan.FormatInput
}

func (f *fakeFormats) GenerateFormat(_ context.Context, in storyplan.FormatInput) (storyplan.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs = append(f.inputs, in)
	return f.res, f.err
}

func dialogueResult() storyplan.Result {
	return storyplan.Result{
		Plan: storyplan.Plan{
			Format: storyplan.FormatDialogue, Language: "en", Hook: "Are you awake?",
			Speakers: []storyplan.Speaker{{Name: "Sam"}, {Name: "Riya"}},
			Scenes: []storyplan.Scene{
				{Narration: "Are you awake? I heard something downstairs.", Speaker: 1, Duration: 4},
				{Narration: "It is three in the morning. Go back to sleep.", Speaker: 2, Duration: 4},
			},
			BackgroundKeywords: []string{"dark kitchen"}, BackgroundType: storyplan.MediaVideo, TotalSeconds: 8,
		},
		Script: storyplan.ScriptLatin, StoryRunes: len(spDialogue), Latency: time.Second, Model: "test-model",
	}
}

func formatBody(format, title, text string) string {
	b, _ := json.Marshal(CreateStoryPlanRequest{Format: format, Title: title, Story: text})
	return string(b)
}

func newFormatEnv(t *testing.T) (*spEnv, *fakeFormats) {
	e := newSPEnv(t)
	f := &fakeFormats{res: dialogueResult()}
	e.h.StoryFormats = f
	return e, f
}

func TestStoryFormats_OffUntilSwitchedOn(t *testing.T) {
	e := newSPEnv(t)
	resp := e.do(t, "POST", "/story-plans", formatBody("dialogue", "", spDialogue), "user1")
	if resp.StatusCode != 400 || decodeErr(t, resp).Code != "FORMAT_UNAVAILABLE" {
		t.Fatalf("status %d body %s", resp.StatusCode, resp.Body)
	}
	if len(e.puts) != 0 || e.planner.calls() != 0 {
		t.Fatal("a refused format spent the allowance or reached the model")
	}
	var l StoryPlanLimits
	_ = json.Unmarshal([]byte(e.do(t, "GET", "/story-plans/limits", "", "").Body), &l)
	if strings.Join(l.Formats, ",") != "story" {
		t.Fatalf("formats %v", l.Formats)
	}
}

func TestStoryFormats_CreateADialoguePlan(t *testing.T) {
	e, f := newFormatEnv(t)
	resp := e.do(t, "POST", "/story-plans", formatBody("Dialogue", "", spDialogue), "user1")
	if resp.StatusCode != 201 {
		t.Fatalf("status %d body %s", resp.StatusCode, resp.Body)
	}
	got := decodePlan(t, resp)
	if got.Plan == nil || got.Plan.Format != "dialogue" || len(got.Plan.Speakers) != 2 || got.Plan.Scenes[1].Speaker != 2 {
		t.Fatalf("plan %+v", got.Plan)
	}
	if len(f.inputs) != 1 || f.inputs[0].Format != "dialogue" || f.inputs[0].Text != spDialogue || e.planner.calls() != 0 {
		t.Fatalf("inputs %+v story calls %d", f.inputs, e.planner.calls())
	}
	last := e.puts[len(e.puts)-1]
	if strings.Contains(last["plan"].(*dbtypes.AttributeValueMemberS).Value, `"format":"dialogue"`) == false {
		t.Fatal("the format is not stored with the plan")
	}
	if _, ok := last["autoPick"]; ok {
		t.Fatal("auto-pick ran on a dialogue")
	}
	var l StoryPlanLimits
	_ = json.Unmarshal([]byte(e.do(t, "GET", "/story-plans/limits", "", "").Body), &l)
	if strings.Join(l.Formats, ",") != "story,reddit,dialogue,chat" || l.MaxLines != storyplan.MaxLines {
		t.Fatalf("limits %+v", l)
	}
}

func TestStoryFormats_InputIsCheckedBeforeAnythingIsSpent(t *testing.T) {
	e, f := newFormatEnv(t)
	for name, body := range map[string]string{
		"unknown format": formatBody("poem", "", spDialogue),
		"no speakers":    formatBody("chat", "", "just one long paragraph with no names in it at all"),
		"post, no title": formatBody("reddit", "", spEnglish),
	} {
		resp := e.do(t, "POST", "/story-plans", body, "user1")
		if resp.StatusCode != 400 || decodeErr(t, resp).Code != "VALIDATION_ERROR" {
			t.Fatalf("%s: status %d body %s", name, resp.StatusCode, resp.Body)
		}
	}
	if len(e.puts) != 0 || len(f.inputs) != 0 {
		t.Fatalf("refused input spent something: puts=%d model=%d", len(e.puts), len(f.inputs))
	}
}

func TestStoryFormats_RefusedContentIsAFixedMessageAndCounts(t *testing.T) {
	e, f := newFormatEnv(t)
	f.err = &storyplan.ContentError{Category: storyplan.CategoryHate}
	resp := e.do(t, "POST", "/story-plans", formatBody("chat", "", spDialogue), "user1")
	if resp.StatusCode != 422 {
		t.Fatalf("status %d body %s", resp.StatusCode, resp.Body)
	}
	apiErr := decodeErr(t, resp)
	if apiErr.Code != "CONTENT_REFUSED" || strings.Contains(apiErr.Message, "Sam") || !strings.Contains(apiErr.Message, "hateful") {
		t.Fatalf("error %+v", apiErr)
	}
	last := e.puts[len(e.puts)-1]
	if last["status"].(*dbtypes.AttributeValueMemberS).Value != storyPlanFailed || last["errorCode"].(*dbtypes.AttributeValueMemberS).Value != "content_refused" {
		t.Fatalf("stored %v %v", last["status"], last["errorCode"])
	}
	if storyPlanAttemptIsOurs(last) {
		t.Fatal("a refusal must use the allowance, or the same text could be sent in a loop")
	}
	if strings.Contains(resp.Body+last["errorCode"].(*dbtypes.AttributeValueMemberS).Value, "three in the morning") {
		t.Fatal("the text was echoed or stored")
	}
}

func newFormatPlanReady(t *testing.T) (*spEnv, *fakeStock, string) {
	e, _ := newFormatEnv(t)
	stock := &fakeStock{get: func(r stockmedia.AssetRef) (stockmedia.Asset, error) {
		return stockmedia.Asset{Provider: r.Provider, Type: r.Type, ID: r.ID, Width: 1080, Height: 1920, PreviewURL: "https://example/p.jpg", PageURL: "https://example/" + r.ID}, nil
	}}
	e.h.StockMedia = stock
	resp := e.do(t, "POST", "/story-plans", formatBody("dialogue", "", spDialogue), "user1")
	if resp.StatusCode != 201 {
		t.Fatalf("status %d body %s", resp.StatusCode, resp.Body)
	}
	return e, stock, decodePlan(t, resp).PlanID
}

func TestStoryFormats_ChooseABackground(t *testing.T) {
	e, stock, id := newFormatPlanReady(t)
	body := `{"revision":1,"scenes":[{},{}],"background":{"provider":"pexels","type":"video","id":"555"}}`
	resp := e.do(t, "PUT", "/story-plans/"+id, body, "user1")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d body %s", resp.StatusCode, resp.Body)
	}
	got := decodePlan(t, resp)
	if got.Plan.Background == nil || got.Plan.Background.ID != "555" || got.BackgroundMedia == nil || got.BackgroundMedia.ID != "555" {
		t.Fatalf("background %+v media %+v", got.Plan.Background, got.BackgroundMedia)
	}
	if got.Media != nil {
		t.Fatalf("a plan with no scene picks reports scene media: %+v", got.Media)
	}
	if len(stock.lookups) == 0 || stock.lookups[0].ID != "555" {
		t.Fatalf("the new background was not checked with the provider: %+v", stock.lookups)
	}

	// A line cannot get a picture of its own, and the lines cannot be moved.
	for name, body := range map[string]string{
		"per-line picture": `{"revision":2,"scenes":[{"media":{"provider":"pexels","type":"video","id":"1"}},{}]}`,
		"move":             `{"revision":2,"ops":[{"op":"move","from":1,"to":2}],"scenes":[{},{}]}`,
	} {
		resp := e.do(t, "PUT", "/story-plans/"+id, body, "user1")
		if resp.StatusCode != 400 {
			t.Fatalf("%s: status %d body %s", name, resp.StatusCode, resp.Body)
		}
	}

	stock.get = nil // the provider no longer has it
	resp = e.do(t, "PUT", "/story-plans/"+id, `{"revision":2,"scenes":[{},{}],"background":{"provider":"pexels","type":"video","id":"556"}}`, "user1")
	if resp.StatusCode != 400 || !strings.Contains(decodeErr(t, resp).Message, "background is no longer available") {
		t.Fatalf("status %d body %s", resp.StatusCode, resp.Body)
	}
}

func TestStoryFormats_AStoryCannotGetABackground(t *testing.T) {
	e, _, id := newReadyPlan(t)
	resp := e.do(t, "PUT", "/story-plans/"+id, `{"revision":1,"scenes":[{},{}],"background":{"provider":"pexels","type":"video","id":"555"}}`, "user1")
	if resp.StatusCode != 400 {
		t.Fatalf("status %d body %s", resp.StatusCode, resp.Body)
	}
}

func TestStoryVideos_AFormatPlanBecomesAJobWithAVoicePerSpeaker(t *testing.T) {
	e := newSVEnv(t)
	plan := dialogueResult().Plan
	plan.Background = &storyplan.MediaRef{Provider: "pexels", Type: "video", ID: "555"}
	e.seedPlan(svGoogleUser, svPlanA, 1, storyPlanReady, &plan)
	resp := e.do("POST", "/story-videos", createBody(svPlanA, 1, `,"voices":["Matthew","Amy"]`), svGoogleUser)
	if resp.StatusCode != 202 {
		t.Fatalf("status %d body %s", resp.StatusCode, resp.Body)
	}
	job := e.stored(svGoogleUser, decodeVideo(t, resp).JobID)
	if job.Format != storyplan.FormatDialogue || strings.Join(job.Voices, ",") != "Matthew,Amy" || strings.Join(job.Speakers, ",") != "Sam,Riya" {
		t.Fatalf("job %+v", job)
	}
	for i, s := range job.Scenes {
		if s.Pick != *plan.Background {
			t.Fatalf("scene %d plays %+v", i+1, s.Pick)
		}
	}
}

func TestStoryVideos_AFormatPlanNeedsABackground(t *testing.T) {
	e := newSVEnv(t)
	plan := dialogueResult().Plan
	e.seedPlan(svGoogleUser, svPlanA, 1, storyPlanReady, &plan)
	resp := e.do("POST", "/story-videos", createBody(svPlanA, 1, ""), svGoogleUser)
	if resp.StatusCode != 400 || decodeErr(t, resp).Code != "MISSING_BACKGROUND" {
		t.Fatalf("status %d body %s", resp.StatusCode, resp.Body)
	}
	if e.puts != 0 || len(e.starts) != 0 {
		t.Fatal("a refused video did something")
	}
}
