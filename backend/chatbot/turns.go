package chatbot

import (
	"context"
	"sync"
)

// turns lets one piece of work at a time go on for a number in this process, in the order they came. It
// holds no database connection. Between processes the database's own locks keep a chat in one piece.
type turns struct {
	mu   sync.Mutex
	last map[string]chan struct{} // closed when the newest in line for the number is done
}

// wait takes the number's turn once all before it are done; the function it answers gives the turn back.
func (t *turns) wait(ctx context.Context, num string) (func(), error) {
	before, done := t.join(num)
	if before == nil {
		return done, nil
	}
	select {
	case <-before:
		return done, nil
	case <-ctx.Done():
		go func() { <-before; done() }() // whoever is behind still waits for those before
		return nil, ctx.Err()
	}
}

// try takes the turn only when nobody has it.
func (t *turns) try(num string) (func(), bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.last[num] != nil {
		return nil, false
	}
	_, done := t.add(num)
	return done, true
}

func (t *turns) join(num string) (before chan struct{}, done func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.add(num)
}

// add puts a new turn at the end of the number's line; the caller holds mu.
func (t *turns) add(num string) (before chan struct{}, done func()) {
	if t.last == nil {
		t.last = map[string]chan struct{}{}
	}
	before = t.last[num]
	mine := make(chan struct{})
	t.last[num] = mine
	return before, func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.last[num] == mine {
			delete(t.last, num)
		}
		close(mine)
	}
}
