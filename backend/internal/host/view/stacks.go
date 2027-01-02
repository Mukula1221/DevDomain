package view

import (
	"slices"

	"devdomain/internal/host/containers"
	"devdomain/internal/host/registry"
	"devdomain/lang"
)

// StackState 是一個從 compose 檔或 Dockerfile 建立的 container 現在怎樣。
type StackState struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Engine     string            `json:"engine"`
	File       string            `json:"file"`   // compose 讀的檔案，跟 container 標籤上的一樣
	Source     string            `json:"source"` // 使用者選的檔案
	Dockerfile bool              `json:"dockerfile"`
	Builds     bool              `json:"builds"`   // 可以重新建置
	Doing      string            `json:"doing"`    // create、apply、build、pull、renew，空白是沒有在做事
	Line       string            `json:"line"`     // 最新印出來的一行
	Pulls      []containers.Pull `json:"pulls"`    // 每個 image 下載到哪裡，沒有在下載是空的
	Wrong      string            `json:"wrong"`    // 上次失敗的原因
	Unloaded   bool              `json:"unloaded"` // 是下載 image 失敗，原本的 container 沒有動到
	Changed    bool              `json:"changed"`  // 檔案改過，還沒套用
	Gone       bool              `json:"gone"`     // 找不到檔案

	wrong error
}

// Because 換掉失敗的原因。
func (s StackState) Because(why error) StackState {
	s.Wrong, s.wrong = why.Error(), why
	return s
}

// Said 是換成某一種語言的。
func (s StackState) Said(c lang.Code) StackState {
	if s.wrong != nil {
		s.Wrong = lang.Say(c, s.wrong)
	}
	return s
}

func saidStacks(all []StackState, c lang.Code) []StackState {
	out := []StackState{}
	for _, s := range all {
		out = append(out, s.Said(c))
	}
	return out
}

// Crate 是清單上的一個 container。
type Crate struct {
	registry.Crate
	Finished bool `json:"finished"` // 跑完就結束的，不算沒有啟動
}

// Crates 是全部的 container，和從檔案建立的。
type Crates struct {
	Containers []Crate      `json:"containers"`
	Engines    []string     `json:"engines"`
	Asleep     []string     `json:"asleep"` // 關著的 WSL，打開才看得到裡面有哪些
	Stacks     []StackState `json:"stacks"`
	Lost       []Lost       `json:"lost"`
}

// Lost 是要用到、但是現在問不到的 docker 或 podman。
type Lost struct {
	Engine string `json:"engine"`
	Silent bool   `json:"silent"` // 沒有回應，清單上還留著上次看到的
	Why    string `json:"why"`

	why error
}

// NewLost 記下問不到的原因。
func NewLost(engine string, silent bool, why error) Lost {
	return Lost{Engine: engine, Silent: silent, Why: why.Error(), why: why}
}

// Said 是換成某一種語言的。
func (a Crates) Said(c lang.Code) any {
	a.Stacks, a.Lost = saidStacks(a.Stacks, c), slices.Clone(a.Lost)
	for i, x := range a.Lost {
		a.Lost[i].Why = lang.Say(c, x.why)
	}
	return a
}
