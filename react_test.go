package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMoodReactions(t *testing.T) {
	c := Config{}
	for _, tc := range []struct {
		mood string
		n    int
		want string
	}{{"den", 155, "🔥"}, {"den", 60, "⚡"}, {"den", 12, "😎"}, {"den", 0, "🥱"}, {"tangmanh", 0, "🤯"},
		{"tre", 0, "😴"}, {"ket", 0, "🙈"}, {"huy", 0, "👏"}, {"", 0, ""}} {
		if got := c.moodEmoji(tc.mood, tc.n); got != tc.want {
			t.Errorf("%s %d → %q, muốn %q", tc.mood, tc.n, got, tc.want)
		}
	}
	if (Config{ReactHot: 100}).moodEmoji("den", 120) != "🔥" || (Config{NoReact: true}).moodEmoji("huy", 0) != "" {
		t.Error("mốc tuỳ chỉnh / tắt")
	}
	// gửi tin xe đến → thả 🔥 vào đúng tin vừa gửi
	defer botTestDir(t)()
	var reacts []map[string]interface{}
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/setMessageReaction") {
			var p map[string]interface{}
			_ = json.Unmarshal(b, &p)
			reacts = append(reacts, p)
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":321}}`))
	}))
	defer tg.Close()
	ot := tgBase
	tgBase = tg.URL
	defer func() { tgBase = ot }()
	it := trip("A", 160)
	it.ArrivalTime = it.ExpectedArrivalTime
	out := diffMessages(scanDiff{Arrived: []Transport{it}, Gone: []Transport{trip("B", 1)}}, time.Now())
	cfg := Config{TelegramToken: "t", TelegramChat: "-100"}
	for _, m := range out {
		if !m.Sticker {
			deliver(cfg, m)
		}
	}
	if len(reacts) != 2 || reacts[0]["message_id"].(float64) != 321 || !strings.Contains(toJSON(reacts[0]["reaction"]), "🔥") ||
		!strings.Contains(toJSON(reacts[1]["reaction"]), "👏") {
		t.Fatalf("thả cảm xúc sai: %v", reacts)
	}
	for _, m := range diffMessages(scanDiff{Arrived: []Transport{trip("A", 1)}}, time.Now()) {
		if m.Sticker {
			t.Error("không còn gửi sticker xe tải kèm tin xe đến")
		}
	}
}

func toJSON(v interface{}) string { b, _ := json.Marshal(v); return string(b) }
