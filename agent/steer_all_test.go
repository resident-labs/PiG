package agent

import (
	"testing"
	"time"
)

// dyna patch P29 (PATCHES.md): however a drain races SteerAll, it takes a batch whole.
func TestSteerAllIsNeverSplit(t *testing.T) {
	a := &Agent{steeringQueue: NewPendingMessageQueue(QueueModeAll)}
	const batches, size = 2000, 5
	go func() {
		for range batches {
			var batch []AgentMessage
			for i := range size {
				batch = append(batch, AgentMessage{User: &UserMessage{Role: RoleUser, Timestamp: int64(i)}})
			}
			a.SteerAll(batch)
		}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for got := 0; got < batches*size; {
		drained := a.steeringQueue.Drain()
		if len(drained)%size != 0 {
			t.Fatalf("a drain took %d messages", len(drained))
		}
		for i, message := range drained {
			if message.User.Timestamp != int64(i%size) {
				t.Fatalf("message %d out of order", i)
			}
		}
		got += len(drained)
		if time.Now().After(deadline) {
			t.Fatal("messages lost")
		}
	}
}
