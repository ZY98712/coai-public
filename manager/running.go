package manager

import "sync"

// maxRunning answers at a time per account on the website. Each answer
// holds only a part of what it can cost (there is no reply length limit),
// so many at once could leave the balance far below zero.
const maxRunning = 3

var (
	runningMu sync.Mutex
	running   = map[string]int{}
)

func startRunning(who string) bool {
	runningMu.Lock()
	defer runningMu.Unlock()
	if running[who] >= maxRunning {
		return false
	}
	running[who]++
	return true
}

func stopRunning(who string) {
	runningMu.Lock()
	defer runningMu.Unlock()
	if running[who] <= 1 {
		delete(running, who)
		return
	}
	running[who]--
}
