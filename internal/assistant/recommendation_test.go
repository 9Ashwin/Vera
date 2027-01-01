package assistant

import (
	"context"
	"strings"
	"testing"

	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestShortlistEligibilityAndNoMatch(t *testing.T) {
	candidates := shortlist{MaxPrice: new(100.0), MinAvailable: 2, Items: []catalogCandidate{
		{SKU: "A", Name: "Alpha", Price: 100, Available: 2},
		{SKU: "B", Name: "Beta", Price: 101, Available: 4},
		{SKU: "C", Name: "Gamma", Price: 20, Available: 1},
	}}
	for _, tc := range []struct{ draft, status string }{
		{`{"picks":[]}`, "no_match"},
		{`{}`, "invalid"},
		{`{"picks":[{"sku":"B","reason":"cheap","tradeoff":"short"}]}`, "invalid"},
		{`{"picks":[{"sku":"C","reason":"cheap","tradeoff":"short"}]}`, "invalid"},
		{`{"picks":[{"sku":"A","reason":"only ¥5","tradeoff":"short"}]}`, "invalid"},
		{`{"picks":[{"sku":"A","reason":"fits"}]}`, "invalid"},
	} {
		text, status := candidates.render(tc.draft, false)
		if status != tc.status || strings.Contains(text, "¥") {
			t.Errorf("%s: got %q %q", tc.draft, text, status)
		}
	}
	if _, status := (shortlist{}).render("", true); status != "unavailable" {
		t.Fatalf("lookup failure: %s", status)
	}
	if _, status := (shortlist{Items: []catalogCandidate{}}).render("try SKU-X", true); status != "no_match" {
		t.Fatalf("no candidates: %s", status)
	}
}

func TestRecommendationValidatesBeforeStreaming(t *testing.T) {
	type args struct {
		Recommend bool `json:"recommend"`
	}
	query := MustNewTool("query_product_catalog", "read", func(context.Context, args) (map[string]any, error) {
		return map[string]any{"items": []any{map[string]any{"sku": "SKU-A", "item_name": "Alpha", "price_cny": 99.5, "available": 3}}}, nil
	})
	const draft = `{"picks":[{"sku":"SKU-FAKE","reason":"unsupported","tradeoff":"none"},{"sku":"SKU-A","reason":"Fits your desk.","tradeoff":"Small display."},{"sku":"SKU-A","reason":"duplicate","tradeoff":"none"}]}`
	llm := &fakeADKModel{name: "shortlist", steps: []fakeADKStep{
		func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
			call := &genai.FunctionCall{ID: "catalog", Name: "query_product_catalog", Args: map[string]any{"recommend": true}}
			return []*model.LLMResponse{{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{FunctionCall: call}}}, TurnComplete: true}}, nil
		},
		func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
			return []*model.LLMResponse{{Content: genai.NewContentFromText(draft, genai.RoleModel), TurnComplete: true}}, nil
		},
	}}
	eng := NewEngine(mustTestRouter(t, llm, nil, nil), nil)
	eng.RegisterTool(query)
	var text strings.Builder
	for event, err := range eng.RunStream(t.Context(), RunInput{WorkspaceID: uuid.New(), ConversationID: uuid.New(), UserMessage: "Please recommend a monitor."}) {
		if err != nil {
			t.Fatal(err)
		}
		if ev, ok := event.(*aguievents.TextMessageContentEvent); ok {
			text.WriteString(ev.Delta)
		}
	}
	if len(llm.requests) != 2 {
		t.Fatal("expected exactly one catalog call followed by ranking")
	}
	for i, req := range llm.requests {
		var system strings.Builder
		for _, part := range req.Config.SystemInstruction.Parts {
			system.WriteString(part.Text)
		}
		if strings.Contains(system.String(), recommendationFormat) != (i == 1) {
			t.Errorf("wrong shortlist format scope on model call %d", i+1)
		}
	}
	got := text.String()
	if strings.Count(got, "SKU-A") != 1 || !strings.Contains(got, "¥99.50") || strings.Contains(got, "FAKE") || strings.Contains(got, "picks") || strings.Contains(got, "duplicate") {
		t.Errorf("invalid stream: %s", got)
	}
}
