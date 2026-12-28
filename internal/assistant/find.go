package assistant

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"devdomain/internal/host/control"
	"devdomain/internal/host/registry"
	"devdomain/internal/host/view"
)

// target 是 AI 指定要操作哪一個。
type target struct {
	Folder, Project, Copy, Server string
}

// tell 請 devdomain-host 做事。做不到的原因是給 AI 看的，要寫出該請使用者做什麼。
func (s *assistant) tell(ctx context.Context, method, action string, body, into any) error {
	c, err := s.engine.Store.Load()
	if err != nil {
		return err
	}
	host := s.engine.Host(c.Settings)
	if host == nil {
		return errors.New("DevDomain 這樣啟動沒有自動接上專案的功能。請使用者在 DevDomain 的資料夾改用 " + s.engine.Command("up") + " 啟動")
	}
	if err = host.Call(ctx, method, action, body, into); errors.Is(err, control.ErrDown) {
		return errors.New("DevDomain 的背景程式沒有在跑。請使用者在 DevDomain 的資料夾執行 " + s.engine.Command("up"))
	}
	return err
}

func (s *assistant) look(ctx context.Context) (state view.State, err error) {
	err = s.tell(ctx, http.MethodGet, "state", nil, &state)
	return state, err
}

// spot 是查到的專案和某一份。
type spot struct {
	state   view.State
	project registry.ProjectState
	copy    string // main 或 worktree 的名稱
	// 從資料夾認出來的。剛建好的 worktree 要過幾秒才會出現在清單上，不能再用清單檢查一次
	sure    bool
	servers []string // 沒有指定是空的
}

func (x spot) String() string {
	return x.project.Name + " 的" + registry.After(registry.CopyTitle(x.copy))
}

func (x spot) titles(paths []string) string {
	return view.Join(paths, func(path string) string { return x.project.ServerTitle(view.ServerOf(x.project, path)) })
}

func (s *assistant) find(ctx context.Context, t target) (x spot, err error) {
	if t.Folder == "" && t.Project == "" {
		return x, errors.New("要寫 folder（你現在工作的資料夾）或 project")
	}
	if x.state, err = s.look(ctx); err != nil {
		return x, err
	}
	x.copy = t.Copy
	if t.Folder == "" {
		if x.project, err = x.state.Find(t.Project); err != nil {
			return x, err
		}
	} else {
		var got struct{ Project, Copy string }
		if err := s.tell(ctx, http.MethodPost, "locate", map[string]string{"folder": t.Folder}, &got); err != nil {
			return x, err
		}
		i := slices.IndexFunc(x.state.Projects, func(p registry.ProjectState) bool { return p.ID == got.Project })
		if i < 0 {
			return x, errors.New("專案剛剛從清單移除了")
		}
		x.project = x.state.Projects[i]
		if x.copy == "" {
			x.copy, x.sure = got.Copy, true
		}
	}
	x.servers, err = view.Only(x.project, t.Server)
	return x, err
}

// inFolder 換成某一份正式的名稱，不管有沒有在跑。
func (x *spot) inFolder() error {
	if x.sure {
		return nil
	}
	at, err := view.Folder(x.project, x.copy)
	x.copy = at.Key
	return err
}

// ours 分出這一份裡哪些是從 DevDomain 啟動的。沒有在跑，或沒有一個是，就回傳原因。
func (x *spot) ours() (ours, others []string, err error) {
	at, err := view.Running(x.project, x.copy)
	if err != nil {
		return nil, nil, err
	}
	x.copy = at.Key
	for _, one := range at.Servers {
		switch {
		case len(x.servers) > 0 && !slices.Contains(x.servers, one.Path):
		case one.Ours:
			ours = append(ours, one.Path)
		default:
			others = append(others, one.Path)
		}
	}
	switch {
	case len(ours)+len(others) == 0:
		return nil, nil, fmt.Errorf("%s的%s沒有在跑", registry.Before(x.String()), registry.Before(registry.After(x.titles(x.servers))))
	case len(ours) == 0:
		return nil, nil, fmt.Errorf("%s的%s不是從 DevDomain 啟動的，要請使用者在原本開 server 的地方停掉或重開", registry.Before(x.String()), registry.Before(registry.After(x.titles(others))))
	}
	return ours, others, nil
}
