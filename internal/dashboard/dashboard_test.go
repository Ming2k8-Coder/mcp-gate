package dashboard

import (
	"strings"
	"testing"
)

func TestEmbeddedAssetsNonEmpty(t *testing.T) {
	if len(HTML) == 0 || !strings.Contains(strings.ToLower(HTML), "<!doctype html>") {
		t.Fatalf("expected non-empty embedded index.html with doctype, got len=%d", len(HTML))
	}
	if len(CSS) == 0 {
		t.Fatal("expected non-empty embedded style.css")
	}
	if len(AppMJS) == 0 || len(RemoteAuthMJS) == 0 || len(AgentStageMJS) == 0 || len(AppSwarmJS) == 0 || len(AppOverviewJS) == 0 {
		t.Fatalf("expected all embedded JS modules non-empty: app=%d auth=%d stage=%d swarm=%d overview=%d",
			len(AppMJS), len(RemoteAuthMJS), len(AgentStageMJS), len(AppSwarmJS), len(AppOverviewJS))
	}
	if !strings.Contains(JS, AppMJS) || !strings.Contains(JS, AppSwarmJS) || !strings.Contains(JS, AppOverviewJS) {
		t.Fatal("expected combined JS bundle to include core, swarm, and overview modules")
	}
	if len(IconSVG) == 0 || len(IconPNG) == 0 || len(FaviconICO) == 0 {
		t.Fatalf("expected non-empty icon assets: svg=%d png=%d ico=%d",
			len(IconSVG), len(IconPNG), len(FaviconICO))
	}
	for _, want := range []string{"agentStageCanvas", "stageModeBtn", "stagePartyBtn", "swHandoffBody", "swAuditBody", "gemDispatchDryRunBtn", "swDagView", "swApprovalBody", "swDlqBody", "swDlqRetryAllBtn", "swDlqPurgeBtn", "swThinkingBody", "swThinkingRefreshBtn", "swGanttView"} {
		if !strings.Contains(HTML, want) {
			t.Fatalf("expected dashboard HTML to contain %q", want)
		}
	}
	for _, want := range []string{"/api/gemini/audit", "/api/gemini/handoff", "/api/gemini/dispatch", "/api/gemini/thinking", "/api/approvals", "/api/approvals/decide", "renderRefillRing", "formatRefillCountdown", "renderTaskDAG", "renderApprovalInbox", "renderDlqInspector", "loadGeminiThinking", "renderWorkerGantt"} {
		if !strings.Contains(JS, want) {
			t.Fatalf("expected dashboard JS bundle to reference %q", want)
		}
	}
	if !strings.Contains(CSS, "refill-ring") || !strings.Contains(CSS, "dag-grid") || !strings.Contains(CSS, "gantt-view") {
		t.Fatal("expected dashboard CSS to define refill-ring, dag-grid, and gantt-view styles")
	}
}
