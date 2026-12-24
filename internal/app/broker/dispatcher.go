package broker

import (
	"sync"

	"github.com/samuraisatoshi/ukar/internal/domain/broker"
)

// subscriber is a named delivery channel for a single Subscription.
type subscriber struct {
	id string
	ch chan broker.Message
}

// topicDispatcher manages the fan-out goroutine and ring buffer for one Topic.
// It is created by BrokerEngine.RegisterTopic and stopped by BrokerEngine.Stop.
type topicDispatcher struct {
	topic  *broker.Topic
	ring   *ringBuffer
	inbox  chan broker.Message // receives from Publish
	stopCh chan struct{}

	mu   sync.RWMutex
	subs []*subscriber

	wg sync.WaitGroup
}

func newTopicDispatcher(t *broker.Topic, bufCap int) *topicDispatcher {
	return &topicDispatcher{
		topic:  t,
		ring:   newRingBuffer(bufCap),
		inbox:  make(chan broker.Message, bufCap),
		stopCh: make(chan struct{}),
	}
}

// start launches the dispatch loop. Must be called exactly once.
func (d *topicDispatcher) start() {
	d.wg.Add(1)
	go d.loop()
}

func (d *topicDispatcher) loop() {
	defer d.wg.Done()
	for {
		select {
		case msg, ok := <-d.inbox:
			if !ok {
				return
			}
			d.ring.push(msg)
			d.fanOut(msg)
		case <-d.stopCh:
			// drain remaining messages before exiting
			for {
				select {
				case msg := <-d.inbox:
					d.ring.push(msg)
					d.fanOut(msg)
				default:
					return
				}
			}
		}
	}
}

// fanOut delivers msg to all subscribers non-blockingly (drop if slow).
func (d *topicDispatcher) fanOut(msg broker.Message) {
	d.mu.RLock()
	subs := d.subs
	d.mu.RUnlock()
	for _, s := range subs {
		select {
		case s.ch <- msg:
		default:
			// subscriber is slow — drop delivery (backpressure at subscriber level)
		}
	}
}

// subscribe adds a delivery channel for the given subscription ID.
func (d *topicDispatcher) subscribe(id string, bufCap int) chan broker.Message {
	ch := make(chan broker.Message, bufCap)
	d.mu.Lock()
	d.subs = append(d.subs, &subscriber{id: id, ch: ch})
	d.mu.Unlock()
	return ch
}

// unsubscribe removes the subscriber and closes its channel.
func (d *topicDispatcher) unsubscribe(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, s := range d.subs {
		if s.id == id {
			close(s.ch)
			d.subs = append(d.subs[:i], d.subs[i+1:]...)
			return
		}
	}
}

// stop signals the loop to drain and exit, waits for it, then closes all
// subscriber channels so range-based consumers terminate naturally.
func (d *topicDispatcher) stop() {
	close(d.stopCh)
	d.wg.Wait()

	d.mu.Lock()
	defer d.mu.Unlock()
	for _, s := range d.subs {
		close(s.ch)
	}
	d.subs = nil
}
