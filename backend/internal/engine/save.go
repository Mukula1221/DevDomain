package engine

import (
	"context"
	"math"
	"slices"

	"devdomain/internal/config"
	"devdomain/lang"
)

// savable 是設定裡一筆一筆的東西：網域或 port 轉送。兩種存的步驟一樣，不一樣的寫在這裡。
type savable[T any] struct {
	list  func(c *config.Config) *[]T
	mark  func(x *T) (id *string, rev *int)
	title func(x T, adding bool) *lang.Text // 變更紀錄和事件裡的說法
	check func(ctx context.Context, now config.Config, x T) error
	gone  error // 找不到要改的那一筆
	stale error // 別的地方同時改過了
}

const atEnd = math.MaxInt

// save 新增或修改一筆，編號空白代表新增，放在第 at 個。回傳編號。
func save[T any](ctx context.Context, e *Engine, kind savable[T], x T, at int) (string, error) {
	id, rev := kind.mark(&x)
	adding := *id == ""
	if adding {
		*id, *rev = config.NewID(), 0
	}
	var one config.Config
	*kind.list(&one) = []T{x}
	one = one.Clone()
	config.Normalize(&one)
	tidy := (*kind.list(&one))[0]
	if c, err := e.Store.Load(); err == nil { // 讀不出來的話，下面會說明
		if err := kind.check(ctx, c, tidy); err != nil {
			return *id, err
		}
	}
	return *id, e.Change(ctx, kind.title(tidy, adding), func(c *config.Config) error {
		list := kind.list(c)
		if adding {
			*rev = 1
			*list = slices.Insert(*list, min(max(at, 0), len(*list)), x)
			return nil
		}
		i := kind.find(*list, *id)
		if i < 0 {
			return kind.gone
		}
		if _, now := kind.mark(&(*list)[i]); *now != *rev {
			return kind.stale
		}
		*rev++
		(*list)[i] = x
		return nil
	})
}

func (k savable[T]) find(list []T, id string) int {
	return slices.IndexFunc(list, func(y T) bool { other, _ := k.mark(&y); return *other == id })
}

func (e *Engine) siteEntry() savable[config.Site] {
	return savable[config.Site]{
		list: func(c *config.Config) *[]config.Site { return &c.Sites },
		mark: func(s *config.Site) (*string, *int) { return &s.ID, &s.Rev },
		title: func(s config.Site, adding bool) *lang.Text {
			if adding {
				return lang.T("新增 {name}", s.Title())
			}
			return lang.T("修改 {name}", s.Title())
		},
		check: func(ctx context.Context, now config.Config, s config.Site) error {
			if err := e.checkFolders(ctx, now, s); err != nil {
				return err
			}
			return e.checkCert(now, s)
		},
		gone: ErrGone, stale: ErrStale,
	}
}

func (e *Engine) forwardEntry() savable[config.Forward] {
	return savable[config.Forward]{
		list: func(c *config.Config) *[]config.Forward { return &c.Forwards },
		mark: func(f *config.Forward) (*string, *int) { return &f.ID, &f.Rev },
		title: func(f config.Forward, adding bool) *lang.Text {
			if adding {
				return lang.T("新增 port 轉送「{name}」", f.Title())
			}
			return lang.T("修改 port 轉送「{name}」", f.Title())
		},
		check: e.checkForward,
		gone:  ErrNoForward, stale: ErrForwardStale,
	}
}
