package eventbus

import "sort"

// routerState is the immutable routing truth: which subscriptions exist, which
// are paused, and where each queue group's round-robin cursor stands. The bus
// swaps the whole value atomically; Publish reads it without locks.
type routerState struct {
	registry *registry
	paused   map[string]struct{}
	cursors  map[string]uint64
}

func newRouterState() *routerState {
	state := &routerState{
		registry: newRegistry(),
		paused:   make(map[string]struct{}),
		cursors:  make(map[string]uint64),
	}
	assert(state.registry != nil && state.paused != nil && state.cursors != nil, "newRouterState: nil state")
	return state
}

// withRegistry returns a new state with another registry snapshot. The paused
// and cursor maps are immutable, so they can be shared.
func (s *routerState) withRegistry(reg *registry) *routerState {
	assert(reg != nil, "routerState.withRegistry: nil registry")
	assert(s.paused != nil && s.cursors != nil, "routerState.withRegistry: nil state map")
	return &routerState{registry: reg, paused: s.paused, cursors: s.cursors}
}

func (s *routerState) withoutSubscription(sub *Subscription) *routerState {
	assert(sub != nil, "routerState.withoutSubscription: nil subscription")
	paused := make(map[string]struct{}, len(s.paused))
	for id := range s.paused {
		if id != sub.spec.id {
			paused[id] = struct{}{}
		}
	}
	return &routerState{
		registry: s.registry.remove(sub),
		paused:   paused,
		cursors:  s.cursors,
	}
}

func (s *routerState) withPaused(id string, paused bool) *routerState {
	assert(id != "", "routerState.withPaused: empty subscription id")
	next := make(map[string]struct{}, len(s.paused)+1)
	for existing := range s.paused {
		next[existing] = struct{}{}
	}
	if paused {
		next[id] = struct{}{}
	} else {
		delete(next, id)
	}
	return &routerState{registry: s.registry, paused: next, cursors: s.cursors}
}

func (s *routerState) withCursors(cursors map[string]uint64) *routerState {
	assert(cursors != nil, "routerState.withCursors: nil cursors")
	return &routerState{registry: s.registry, paused: s.paused, cursors: cursors}
}

func (s *routerState) isPaused(id string) bool {
	_, ok := s.paused[id]
	return ok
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
func buildPlan(matched []*Subscription, paused map[string]struct{}, allowed map[string]bool, cursors map[string]uint64) routePlan {
	selected := make([]*Subscription, 0, len(matched))
	groups := make(map[string][]*Subscription, 2)
	var groupOrder []string

	for _, sub := range matched {
		assert(sub != nil, "buildPlan: nil matched subscription")
		assert(sub.spec.id != "", "buildPlan: subscription has no id")
		if _, isPaused := paused[sub.spec.id]; isPaused {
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
