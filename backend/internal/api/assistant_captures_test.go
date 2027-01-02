package api

import (
	"strings"
	"testing"

	"devdomain/internal/config"
	"devdomain/internal/engine"
	"time"
)

func TestAssistantCaptures(t *testing.T) {
	c, h := openAssistant(t)
	c.bad("read_captures", args{"folder": `C:\work\shop`}, "目前沒有記錄", "請使用者", "「記錄完整內容」")
	c.bad("read_captures", nil, "目前沒有記錄")
	c.bad("read_captures", args{"id": "abcdef12"}, "沒有這一筆")

	ids := c.add(plainSite("static", `{"access_token":"abcdef123456","name":"商品"}`), plainSite("blog", "blog"))
	mine := plainSite("mine", "")
	mine.Type, mine.Project, mine.Server = config.TypeProject, h.shop().ID, "web"
	ids = append(ids, c.add(mine)...)
	err := c.s.Engine.Watch(t.Context(), func(all engine.Watching) {
		for _, id := range ids {
			all[engine.SiteKey(id)] = engine.Watched{Until: time.Now().Add(time.Hour)}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	c.bad("read_captures", nil, "還沒有記下", "!沒有在記")
	c.browse("POST", "static.localhost", "/login?code=abc123&page=2", `{"password":"hunter2","user":"demo"}`)
	c.browse("GET", "blog.localhost", "/", "")
	c.browse("GET", "mine.localhost", "/mine", "")
	c.captured(3)

	list := c.good("read_captures", nil, "200  POST  static.localhost/login?code=<已遮蔽:密鑰>&page=2", "blog.localhost/", "application/json", "id=", "!abc123", "!hunter2", "!商品")
	c.good("read_captures", args{"domain": "blog.localhost"}, "blog.localhost/", "!static")
	c.good("read_captures", args{"project": "shop"}, "mine.localhost/mine", "!static", "!blog")
	c.good("read_captures", args{"search": "LOGIN", "lines": 1}, "static.localhost/login", "!blog")
	c.bad("read_captures", args{"search": "abc123"}, "沒有符合") // 遮掉的內容不能用搜尋試出來
	c.good("read_captures", args{"errors_only": true}, "mine.localhost", "!static")

	_, rest, _ := strings.Cut(list[strings.Index(list, "static.localhost"):], "id=")
	id := strings.Fields(rest)[0]
	c.good("read_captures", args{"id": id}, "POST http://static.localhost", "Cookie: <已遮蔽:密鑰>", `"password":"<已遮蔽:密鑰>"`, `"user":"demo"`, `"access_token":"<已遮蔽:密鑰>"`, "商品", "Content-Type: application/json", "!sid=secret", "!hunter2", "!abcdef123456")

	c.s.Engine.MCPMaxText = 1000
	c.browse("POST", "blog.localhost", "/big", strings.Repeat("很長的內容", 2000))
	c.captured(4)
	list = c.good("read_captures", args{"search": "/big"})
	_, rest, _ = strings.Cut(list, "id=")
	if got := c.good("read_captures", args{"id": strings.Fields(rest)[0]}, "很長的內容", "後面太長", "blog"); len([]rune(got)) > 1500 {
		t.Errorf("超過上限：%d 個字", len([]rune(got)))
	}
}
