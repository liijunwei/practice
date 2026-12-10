package eventbus

import "testing"

func TestMatchTopic(t *testing.T) {
	tests := []struct {
		pattern string
		topic   string
		want    bool
	}{
		{"orders.created", "orders.created", true},
		{"orders.created", "orders.created.v2", false},
		{"orders.*", "orders.created", true},
		{"orders.*", "orders.created.v2", false},
		{"orders.*.paid", "orders.42.paid", true},
		{"orders.*.paid", "orders.paid", false},
		{"orders.#", "orders", true},
		{"orders.#", "orders.created", true},
		{"orders.#", "orders.created.v2", true},
		{"orders.#", "payments.created", false},
		{"#", "anything.at.all", true},
		{"#", "single", true},
		{"*", "single", true},
		{"*", "two.parts", false},
		{"orders.#.paid", "orders.42.paid", false},
		{"", "orders", false},
		{"orders", "", false},
	}
	for _, test := range tests {
		if got := matchTopic(test.pattern, test.topic); got != test.want {
			t.Errorf("matchTopic(%q, %q)=%v, want %v", test.pattern, test.topic, got, test.want)
		}
	}
}

func TestValidatePattern(t *testing.T) {
	valid := []string{"orders", "orders.created", "orders.*", "orders.#", "#", "*", "orders.*.paid"}
	for _, pattern := range valid {
		if err := validatePattern(pattern); err != nil {
			t.Errorf("validatePattern(%q) = %v, want nil", pattern, err)
		}
	}
	invalid := []string{"", ".orders", "orders.", "orders..paid", "orders.#.paid", "orders.**", "orders.a*b", "##"}
	for _, pattern := range invalid {
		if err := validatePattern(pattern); err == nil {
			t.Errorf("validatePattern(%q) = nil, want error", pattern)
		}
	}
}

func TestValidateTopic(t *testing.T) {
	valid := []string{"orders", "orders.created", "_reply.abc", "a-b.c_d"}
	for _, topic := range valid {
		if err := validateTopic(topic); err != nil {
			t.Errorf("validateTopic(%q) = %v, want nil", topic, err)
		}
	}
	invalid := []string{"", "orders.*", "orders.#", ".orders", "orders.", "orders..paid"}
	for _, topic := range invalid {
		if err := validateTopic(topic); err == nil {
			t.Errorf("validateTopic(%q) = nil, want error", topic)
		}
	}
}
