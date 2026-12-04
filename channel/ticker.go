package channel

import "chat/utils"

func NewTicker(seq Sequence, group string) *Ticker {
	stack := make(Sequence, 0)
	for _, channel := range seq {
		if channel.IsHitGroup(group) {
			stack = append(stack, channel)
		}
	}

	stack.Sort()

	return &Ticker{
		Sequence: stack,
	}
}

// Next returns the next channel to try: the channels of the highest
// priority first, picked by weight, each once; then the next priority.
// (It used to pick one channel per priority and skip the others, so when
// that one failed, the other channels of the same priority were never
// tried.)
func (t *Ticker) Next() *Channel {
	for t.Cursor < len(t.Sequence) {
		priority := t.Sequence[t.Cursor].GetPriority()
		end := t.Cursor
		var untried Sequence
		for end < len(t.Sequence) && t.Sequence[end].GetPriority() == priority {
			if !t.tried[t.Sequence[end]] {
				untried = append(untried, t.Sequence[end])
			}
			end++
		}
		if len(untried) == 0 {
			t.Cursor = end
			continue
		}
		channel := pickByWeight(untried)
		if t.tried == nil {
			t.tried = map[*Channel]bool{}
		}
		t.tried[channel] = true
		if len(untried) == 1 {
			t.Cursor = end
		}
		return channel
	}
	return nil
}

// pickByWeight picks one channel at random, in proportion to the weights
// (all alike when no weight is set).
func pickByWeight(stack Sequence) *Channel {
	total := 0
	for _, channel := range stack {
		if w := channel.GetWeight(); w > 0 {
			total += w
		}
	}
	if total <= 0 {
		return stack[utils.Intn(len(stack))]
	}
	cursor := utils.Intn(total)
	for _, channel := range stack {
		if w := channel.GetWeight(); w > 0 {
			cursor -= w
			if cursor < 0 {
				return channel
			}
		}
	}
	return stack[0]
}

func (t *Ticker) IsDone() bool {
	return t.Cursor >= len(t.Sequence)
}

func (t *Ticker) IsEmpty() bool {
	return len(t.Sequence) == 0
}
