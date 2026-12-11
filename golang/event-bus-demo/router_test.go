package eventbus

import "testing"

func planSub(id, topic, group string, priority int, seq uint64) *Subscription {
	return &Subscription{spec: subscriptionSpec{
		id: id, seq: seq, topic: topic, name: id, group: group, priority: priority,
	}}
}

func TestBuildPlanIsPureAndDeterministic(t *testing.T) {
	validatorA := planSub("a", "orders.created", "validators", 0, 1)
	validatorB := planSub("b", "orders.created", "validators", 0, 2)
	audit := planSub("audit", "orders.#", "", 100, 3)
	notifier := planSub("notifier", "orders.created", "", 0, 4)

	matched := []*Subscription{validatorA, validatorB, audit, notifier}
	status := map[string]subscriptionStatus{
		"a": subscriptionActive, "b": subscriptionActive,
		"audit": subscriptionActive, "notifier": subscriptionActive,
	}
	allowed := map[string]bool{"a": true, "b": true, "audit": true, "notifier": true}
	cursors := map[string]uint64{}

	first := buildPlan(matched, status, allowed, cursors)
	if !first.cursorsMoved {
		t.Fatal("group cursors should move")
	}
	if len(cursors) != 0 {
		t.Fatalf("buildPlan mutated its input cursors: %v", cursors)
	}
	if first.cursors[groupKey(validatorA)] != 1 {
		t.Fatalf("cursor=%d, want 1", first.cursors[groupKey(validatorA)])
	}
	if len(first.targets) != 3 {
		t.Fatalf("targets=%d, want 3", len(first.targets))
	}
	if first.targets[0].spec.id != "audit" {
		t.Fatalf("priority order broken: %v", ids(first.targets))
	}
	if first.targets[1].spec.id != "a" || first.targets[2].spec.id != "notifier" {
		t.Fatalf("unexpected targets: %v", ids(first.targets))
	}

	second := buildPlan(matched, status, allowed, first.cursors)
	if second.targets[1].spec.id != "b" {
		t.Fatalf("second round-robin pick=%q, want b", second.targets[1].spec.id)
	}
}

func TestBuildPlanSkipsPausedAndFiltered(t *testing.T) {
	first := planSub("a", "orders.created", "validators", 0, 1)
	second := planSub("b", "orders.created", "validators", 0, 2)
	matched := []*Subscription{first, second}
	allowed := map[string]bool{"a": true, "b": true}

	plan := buildPlan(matched, map[string]subscriptionStatus{"a": subscriptionPaused, "b": subscriptionActive}, allowed, nil)
	if len(plan.targets) != 1 || plan.targets[0].spec.id != "b" {
		t.Fatalf("paused selection=%v", ids(plan.targets))
	}
	if plan.cursors[groupKey(first)] != 1 {
		t.Fatalf("cursor should advance with one member: %v", plan.cursors)
	}

	plan = buildPlan(matched, map[string]subscriptionStatus{"a": subscriptionActive, "b": subscriptionActive}, map[string]bool{"a": false, "b": true}, nil)
	if len(plan.targets) != 1 || plan.targets[0].spec.id != "b" {
		t.Fatalf("filtered selection=%v", ids(plan.targets))
	}
}

func TestRouterStateTransitions(t *testing.T) {
	sub := planSub("s1", "orders.created", "", 0, 1)
	state := newRouterState().withSubscribed(sub)
	if state.isPaused("s1") {
		t.Fatal("new state should not be paused")
	}

	paused := state.withPaused("s1", true)
	if !paused.isPaused("s1") {
		t.Fatal("pause transition lost")
	}
	if state.isPaused("s1") {
		t.Fatal("withPaused mutated the old snapshot")
	}

	resumed := paused.withPaused("s1", false)
	if resumed.isPaused("s1") {
		t.Fatal("resume transition lost")
	}

	removed := paused.withoutSubscription(sub)
	if removed.isPaused("s1") {
		t.Fatal("removal kept the pause entry")
	}
	if got := len(removed.registry.snapshot()); got != 0 {
		t.Fatalf("registry has %d subs after removal", got)
	}
	if got := len(paused.registry.snapshot()); got != 1 {
		t.Fatalf("removal mutated the old snapshot: %d", got)
	}
}

func ids(subs []*Subscription) []string {
	out := make([]string, 0, len(subs))
	for _, sub := range subs {
		out = append(out, sub.spec.id)
	}
	return out
}
