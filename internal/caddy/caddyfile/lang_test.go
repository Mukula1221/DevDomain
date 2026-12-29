package caddyfile

import (
	"strings"
	"testing"
)

// 提示頁的語言：使用者選的優先，再來是瀏覽器，都沒有就用系統的。
func TestNoticeLanguage(t *testing.T) {
	t.Parallel()
	_, on := hostProgram(t)
	auto := startCaddy(t, newConfig(t), nil, on)
	chosen := startCaddy(t, newConfig(t), nil, on, func(e *Env) { e.Chosen = "ko" })
	system := startCaddy(t, newConfig(t), nil, on, func(e *Env) { e.Lang = "fr" })
	for _, c := range []struct {
		name   string
		from   *caddyServer
		accept string
		wants  []string
	}{
		{"都不知道", auto, "", []string{`<html lang="zh-Hant-TW"`, "<h1>沒有 missing-x.localhost 這個網域</h1>"}},
		{"瀏覽器是德文", auto, "de-AT,de;q=0.9,en;q=0.8", []string{`<html lang="de"`, "<h1>Die Domain missing-x.localhost gibt es nicht</h1>"}},
		{"瀏覽器是葡萄牙文", auto, "pt-PT", []string{`<html lang="pt-BR"`, "<h1>O domínio missing-x.localhost não existe</h1>"}},
		{"瀏覽器是沒有支援的語言", auto, "sv-SE,sv;q=0.9", []string{`<html lang="en"`, "<h1>There's no domain missing-x.localhost</h1>"}},
		{"前面的沒有支援，看後面的", auto, "sv-SE,ja;q=0.8", []string{`<html lang="ja"`, "<h1>missing-x.localhost というドメインはありません</h1>"}},
		{"從右寫到左", auto, "ar", []string{`<html lang="ar" dir="rtl"`, "<bdi>missing-x.localhost</bdi>"}},
		{"使用者選了韓文", chosen, "de", []string{`<html lang="ko"`, "<h1>missing-x.localhost 도메인이 없습니다</h1>"}},
		{"瀏覽器沒說，用系統的", system, "*", []string{`<html lang="fr"`, "<h1>Le domaine missing-x.localhost n’existe pas</h1>"}},
	} {
		headers := []string{"Accept", "text/html"}
		if c.accept != "" {
			headers = append(headers, "Accept-Language", c.accept)
		}
		r := c.from.get(t, c.from.https("missing-x.localhost", "/"), headers...)
		if r.status != 404 || !strings.HasPrefix(r.body, "<!doctype html>") {
			t.Errorf("%s：得到 %d %s", c.name, r.status, r.body)
		}
		for _, want := range c.wants {
			if !strings.Contains(r.body, want) {
				t.Errorf("%s：少了 %s\n%s", c.name, want, r.body)
			}
		}
	}
}
