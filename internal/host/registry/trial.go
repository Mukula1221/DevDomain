package registry

import (
	"encoding/json"
	"maps"
	"slices"
)

// Trial 是一份複本，怎麼改都不會存，也不影響現在的。用來檢查使用者填的對不對，規則跟真的儲存時是同一份。
func (r *Registry) Trial() (*Registry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	b, err := json.Marshal(r.data)
	if err != nil {
		return nil, err
	}
	t := &Registry{
		Holder: r.Holder, file: r.file, trial: true, shares: r.shares, now: r.now,
		seen: slices.Clone(r.seen), loose: slices.Clone(r.loose), jobs: slices.Clone(r.jobs),
		assigned: maps.Clone(r.assigned), picked: maps.Clone(r.picked), opened: maps.Clone(r.opened), blocked: maps.Clone(r.blocked), links: maps.Clone(r.links), fresh: maps.Clone(r.fresh),
		containers: slices.Clone(r.containers), crates: slices.Clone(r.crates), engines: slices.Clone(r.engines), asleep: slices.Clone(r.asleep),
	}
	return t, json.Unmarshal(b, &t.data)
}
