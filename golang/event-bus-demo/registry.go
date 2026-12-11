package eventbus

import (
	"maps"
	"time"
)

// subscriptionSpec is the immutable half of a subscription. Runtime state
// (queues, workers, counters, pause flag) lives on Subscription itself.
type subscriptionSpec struct {
	id             string
	seq            uint64
	topic          string
	name           string
	durable        string
	group          string
	priority       int
	ordered        bool
	filter         func(Event) bool
	retry          RetryPolicy
	handlerTimeout time.Duration
	backpressure   BackpressurePolicy
}

// registry is an immutable snapshot of the registered subscriptions. Mutating
// operations return a new registry; the bus swaps the pointer atomically.
//
// The slice and maps are never modified after construction, so Publish can read
// a snapshot without locks while Subscribe/Unsubscribe build a replacement.
type registry struct {
	subs    []*Subscription
	durable map[string]*Subscription
	names   map[string]struct{}
}

func newRegistry() *registry {
	return &registry{
		subs:    nil,
		durable: make(map[string]*Subscription),
		names:   make(map[string]struct{}),
	}
}

func (r *registry) add(sub *Subscription) *registry {
	assert(sub != nil, "registry.add: nil subscription")
	assert(sub.spec.id != "", "registry.add: subscription has no id")
	assert(sub.spec.name != "", "registry.add: subscription %q has no name", sub.spec.id)
	assert(sub.spec.topic != "", "registry.add: subscription %q has no topic", sub.spec.id)
	assert(sub.spec.seq > 0, "registry.add: subscription %q has invalid sequence %d", sub.spec.id, sub.spec.seq)
	assert(!r.hasName(sub.spec.name), "registry.add: duplicate name %q", sub.spec.name)
	if sub.spec.durable != "" {
		assert(r.durableByName(sub.spec.durable) == nil, "registry.add: duplicate durable name %q", sub.spec.durable)
	}
	subs := make([]*Subscription, len(r.subs)+1)
	copy(subs, r.subs)
	subs[len(r.subs)] = sub

	durable := maps.Clone(r.durable)
	if durable == nil {
		durable = make(map[string]*Subscription)
	}
	if sub.spec.durable != "" {
		durable[sub.spec.durable] = sub
	}

	names := maps.Clone(r.names)
	if names == nil {
		names = make(map[string]struct{})
	}
	names[sub.spec.name] = struct{}{}

	next := &registry{subs: subs, durable: durable, names: names}
	assert(len(next.names) == len(next.subs), "registry.add: names/subs size mismatch")
	return next
}

func (r *registry) remove(sub *Subscription) *registry {
	assert(sub != nil, "registry.remove: nil subscription")
	subs := make([]*Subscription, 0, len(r.subs))
	found := false
	for _, existing := range r.subs {
		if existing != sub {
			subs = append(subs, existing)
		} else {
			found = true
		}
	}
	assert(found, "registry.remove: subscription %q is not registered", sub.spec.id)

	durable := maps.Clone(r.durable)
	if durable == nil {
		durable = make(map[string]*Subscription)
	}
	if sub.spec.durable != "" {
		delete(durable, sub.spec.durable)
	}

	names := maps.Clone(r.names)
	if names == nil {
		names = make(map[string]struct{})
	}
	delete(names, sub.spec.name)

	next := &registry{subs: subs, durable: durable, names: names}
	assert(len(next.names) == len(next.subs), "registry.remove: names/subs size mismatch")
	return next
}

func (r *registry) hasName(name string) bool {
	_, ok := r.names[name]
	return ok
}

func (r *registry) durableByName(name string) *Subscription {
	return r.durable[name]
}

// matching returns the subscriptions whose topic pattern matches topic. It is a
// pure read of the immutable snapshot.
func (r *registry) matching(topic string) []*Subscription {
	assert(topic != "", "registry.matching: empty topic")
	if len(r.subs) == 0 {
		return nil
	}
	matched := make([]*Subscription, 0, len(r.subs))
	for _, sub := range r.subs {
		if matchTopic(sub.spec.topic, topic) {
			matched = append(matched, sub)
		}
	}
	return matched
}

// snapshot returns a copy of the registered subscription handles.
func (r *registry) snapshot() []*Subscription {
	if len(r.subs) == 0 {
		return nil
	}
	out := make([]*Subscription, len(r.subs))
	copy(out, r.subs)
	return out
}
