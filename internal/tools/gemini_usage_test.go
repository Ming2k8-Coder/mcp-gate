package tools

import "testing"

func TestParseGeminiUsageText(t *testing.T) {
	sample := `Hạn mức sử dụng
PRO
Bạn đã đạt đến hạn mức sử dụng
Mức sử dụng hiện tại
Đã sử dụng 100%
Đặt lại lúc 00:28
Hạn mức hằng tuần
Đặt lại vào 29 thg 12 lúc 16:28
Đã sử dụng 16%`

	q, ok := parseGeminiUsageText(sample)
	if !ok {
		t.Fatal("expected parseGeminiUsageText to succeed")
	}
	if q.CurrentPercent != 100 || q.WeeklyPercent != 16 {
		t.Fatalf("unexpected percents: current=%d weekly=%d", q.CurrentPercent, q.WeeklyPercent)
	}
	if !q.Exhausted {
		t.Fatal("expected Exhausted=true")
	}
	if q.CurrentReset != "00:28" || q.WeeklyReset != "29 thg 12 lúc 16:28" {
		t.Fatalf("unexpected resets: current=%q weekly=%q", q.CurrentReset, q.WeeklyReset)
	}

	qEn, ok := parseGeminiUsageText("Current usage: 42% used. Weekly limit: 12% used.")
	if !ok || qEn.CurrentPercent != 42 || qEn.CurrentRemaining != 58 || qEn.WeeklyPercent != 12 || qEn.WeeklyRemaining != 88 || qEn.Exhausted {
		t.Fatalf("unexpected EN parse: %+v ok=%v", qEn, ok)
	}

	if ts, exhausted := parseVxUbXbRefill(`[["wrb.fr","VxUbXb","[[[8,null,\"msg\",null,[1798514904,488719000]]]]"]]`); !exhausted || ts != 1798514904 {
		t.Fatalf("expected (1798514904, true), got (%d, %v)", ts, exhausted)
	}
	if _, exhausted := parseVxUbXbRefill(`[["wrb.fr","VxUbXb","[[]]"]]`); exhausted {
		t.Fatal("expected exhausted=false for empty VxUbXb buckets")
	}
}
