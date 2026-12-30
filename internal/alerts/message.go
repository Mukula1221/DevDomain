package alerts

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"devdomain/internal/config"
	"devdomain/internal/mask"
	"devdomain/lang"
)

const (
	mostItems = 10
	longest   = 200  // 一件事最多幾個字
	discord   = 2000 // Discord 一則最多幾個字
)

// Message 是一則通知。
type Message struct {
	id    string // 重送時一樣，對方才知道是同一則
	at    time.Time
	lines []string
	items []Item
}

// New 用 c 這種語言寫一則通知。
func New(items []Item, now time.Time, c lang.Code) Message {
	m := Message{id: rand.Text(), at: now, items: []Item{}}
	for _, item := range items {
		item.Text = short(mask.TextIn(c, item.Text))
		m.items = append(m.items, item)
		if len(m.lines) == mostItems {
			continue
		}
		line := item.Text
		if item.Count > 1 {
			line += fmt.Sprintf(" ×%d", item.Count)
		}
		m.lines = append(m.lines, line)
	}
	if more := len(items) - mostItems; more > 0 {
		m.lines = append(m.lines, lang.T("另有{n}件，請在 DevDomain 的「記錄」檢視", more).In(c))
	}
	return m
}

// Test 是測試用的那一則。
func Test(now time.Time, c lang.Code) Message {
	m := New(nil, now, c)
	m.lines = []string{lang.T("這是測試通知，之後的異常會傳送到這裡。").In(c)}
	return m
}

// short 變成一行，太長的切掉。
func short(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > longest {
		return string(r[:longest-1]) + "…"
	}
	return text
}

var (
	forSlack   = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	forDiscord = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`)
)

type object = map[string]any

// body 是照各家的格式寫好的內容。
func (m Message) body(to string) ([]byte, error) {
	text := strings.Join(m.lines, "\n")
	switch to {
	case config.AlertSlack:
		return json.Marshal(object{"text": "*DevDomain*\n" + forSlack.Replace(text)})
	case config.AlertDiscord:
		content := []rune("**DevDomain**\n" + forDiscord.Replace(text))
		return json.Marshal(object{"content": string(content[:min(len(content), discord)]), "allowed_mentions": object{"parse": []string{}}})
	case config.AlertTeams:
		blocks := []object{{"type": "TextBlock", "text": "DevDomain", "weight": "Bolder"}}
		for _, line := range m.lines {
			blocks = append(blocks, object{"type": "TextBlock", "text": line, "wrap": true, "spacing": "Small"})
		}
		card := object{"$schema": "http://adaptivecards.io/schemas/adaptive-card.json", "type": "AdaptiveCard", "version": "1.2", "body": blocks}
		return json.Marshal(object{"type": "message", "attachments": []object{{"contentType": "application/vnd.microsoft.card.adaptive", "contentUrl": nil, "content": card}}})
	}
	return json.Marshal(object{"text": text, "events": m.items})
}

// headers 照 CloudEvents 的規定說明是哪一則，只有自己的網址要。
func (m Message) headers(to string, h http.Header) {
	h.Set("Content-Type", "application/json")
	h.Set("User-Agent", "DevDomain")
	if to == config.AlertJSON {
		h.Set("ce-specversion", "1.0")
		h.Set("ce-id", m.id)
		h.Set("ce-source", "devdomain")
		h.Set("ce-type", "devdomain.alert")
		h.Set("ce-time", m.at.Format(time.RFC3339))
	}
}
