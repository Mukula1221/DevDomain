package scan

// Under 往上找，看 pid 是不是 roots 裡某個程式開的，隔幾層都算。
func Under(pid int, roots map[int]bool) (root int, ok bool) {
	for range 64 {
		if roots[pid] {
			return pid, true
		}
		at, alive := birthday(pid)
		up, known := parentOf(pid)
		born, exists := birthday(up)
		if !alive || !known || !exists || up == pid || born > at { // 比自己還晚開始的，是 PID 被別的程式拿去用了
			return 0, false
		}
		pid = up
	}
	return 0, false
}

// walk 找出 pid 底下的所有程式。PID 會重複使用，比上層還早開始的不是真的下層程式。
func walk(pid int, children map[int][]int, birthday func(int) (int64, bool)) []int {
	var out []int
	seen := map[int]bool{pid: true}
	var visit func(int)
	visit = func(parent int) {
		born, ok := birthday(parent)
		for _, c := range children[parent] {
			at, alive := birthday(c)
			if seen[c] || !alive || (ok && at < born) {
				continue
			}
			seen[c] = true
			out = append(out, c)
			visit(c)
		}
	}
	visit(pid)
	return out
}
