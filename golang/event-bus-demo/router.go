package eventbus

import "sort"

// subscriptionStatus is routing liveness. Membership in registry is the only
// source of "this subscription exists"; status adds paused/active.
type subscriptionStatus uint8

const (
	subscriptionActive subscriptionStatus = iota
	subscriptionPaused
)

// routerState is the immutable routing truth: which subscriptions exist, their
// status, and where each queue group's round-robin cursor stands. The bus swaps
// the whole value atomically; Publish reads it without locks.
type routerState struct {
	registry *registry
	status   map[string]subscriptionStatus
	cursors  map[string]uint64
}

func newRouterState() *routerState {
	state := &routerState{
		registry: newRegistry(),
		status:   make(map[string]subscriptionStatus),
		cursors:  make(map[string]uint64),
	}
	assert(state.registry != nil && state.status != nil && state.cursors != nil, "newRouterState: nil state")
	return state
}

// withSubscribed adds a subscription and marks it active.
func (s *routerState) withSubscribed(sub *Subscription) *routerState {
	assert(sub != nil, "routerState.withSubscribed: nil subscription")
	assert(!s.has(sub.spec.id), "routerState.withSubscribed: duplicate subscription %q", sub.spec.id)
	status := make(map[string]subscriptionStatus, len(s.status)+1)
	for id, state := range s.status {
		status[id] = state
	}
	status[sub.spec.id] = subscriptionActive
	return &routerState{
		registry: s.registry.add(sub),
		status:   status,
		cursors:  s.cursors,
	}
}

func (s *routerState) withoutSubscription(sub *Subscription) *routerState {
	assert(sub != nil, "routerState.withoutSubscription: nil subscription")
	assert(s.has(sub.spec.id), "routerState.withoutSubscription: unknown subscription %q", sub.spec.id)
	status := make(map[string]subscriptionStatus, len(s.status))
	for id, state := range s.status {
		if id != sub.spec.id {
			status[id] = state
		}
	}
	return &routerState{
		registry: s.registry.remove(sub),
		status:   status,
		cursors:  s.cursors,
	}
}

func (s *routerState) withPaused(id string, paused bool) *routerState {
	assert(id != "", "routerState.withPaused: empty subscription id")
	assert(s.has(id), "routerState.withPaused: unknown subscription %q", id)
	status := make(map[string]subscriptionStatus, len(s.status))
	for existing, state := range s.status {
		status[existing] = state
	}
	if paused {
		status[id] = subscriptionPaused
	} else {
		status[id] = subscriptionActive
	}
	return &routerState{registry: s.registry, status: status, cursors: s.cursors}
}

func (s *routerState) withCursors(cursors map[string]uint64) *routerState {
	assert(cursors != nil, "routerState.withCursors: nil cursors")
	return &routerState{registry: s.registry, status: s.status, cursors: cursors}
}

func (s *routerState) has(id string) bool {
	_, ok := s.registryByName(id)
	return ok
}

func (s *routerState) registryByName(id string) (*Subscription, bool) {
	for _, sub := range s.registry.subs {
		if sub.spec.id == id {
			return sub, true
		}
	}
	return nil, false
}

func (s *routerState) isPaused(id string) bool {
	return s.status[id] == subscriptionPaused
}

func (s *routerState) isActive(id string) bool {
	return s.status[id] == subscriptionActive
}

// routePlan is a pure value: the selected targets and the next cursor map.
type routePlan struct {
	targets      []*Subscription
	cursors      map[string]uint64
	cursorsMoved bool
}

// buildPlan is pure: given matched subscriptions, the paused set, the
// filter-allowed set and the current cursors, it selects targets and advances
// queue-group cursors. No input map or slice is modified.
func buildPlan(matched []*Subscription, status map[string]subscriptionStatus, allowed map[string]bool, cursors map[string]uint64) routePlan {
	selected := make([]*Subscription, 0, len(matched))
	groups := make(map[string][]*Subscription, 2)
	var groupOrder []string

	for _, sub := range matched {
		assert(sub != nil, "buildPlan: nil matched subscription")
		assert(sub.spec.id != "", "buildPlan: subscription has no id")
		state, ok := status[sub.spec.id]
		assert(ok, "buildPlan: subscription %q has no status", sub.spec.id)
		if state == subscriptionPaused {
			continue
		}
		if !allowed[sub.spec.id] {
			continue
		}
		if sub.spec.group == "" {
			selected = append(selected, sub)
			continue
		}
		key := groupKey(sub)
		if _, exists := groups[key]; !exists {
			groupOrder = append(groupOrder, key)
		}
		groups[key] = append(groups[key], sub)
	}

	nextCursors := cursors
	if len(groupOrder) > 0 {
		nextCursors = make(map[string]uint64, len(cursors)+len(groupOrder))
		for key, cursor := range cursors {
			nextCursors[key] = cursor
		}
		for _, key := range groupOrder {
			members := groups[key]
			assert(len(members) > 0, "buildPlan: empty group %q", key)
			cursor := nextCursors[key]
			index := int(cursor % uint64(len(members)))
			assert(index >= 0 && index < len(members), "buildPlan: group cursor out of range: %d/%d", index, len(members))
			selected = append(selected, members[index])
			nextCursors[key] = cursor + 1
		}
	}

	assert(len(selected) <= len(matched), "buildPlan: selected more targets than candidates")
	seen := make(map[string]struct{}, len(selected))
	for _, sub := range selected {
		_, duplicate := seen[sub.spec.id]
		assert(!duplicate, "buildPlan: duplicate selected subscription %q", sub.spec.id)
		seen[sub.spec.id] = struct{}{}
	}

	sort.SliceStable(selected, func(i, j int) bool {
		if selected[i].spec.priority != selected[j].spec.priority {
			return selected[i].spec.priority > selected[j].spec.priority
		}
		return selected[i].spec.seq < selected[j].spec.seq
	})

	return routePlan{
		targets:      selected,
		cursors:      nextCursors,
		cursorsMoved: len(groupOrder) > 0,
	}
}

func groupKey(sub *Subscription) string {
	assert(sub != nil, "groupKey: nil subscription")
	assert(sub.spec.topic != "", "groupKey: empty topic")
	assert(sub.spec.group != "", "groupKey: empty group")
	return sub.spec.topic + "\x00" + sub.spec.group
}
