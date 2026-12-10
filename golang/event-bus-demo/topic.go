package eventbus

import (
	"errors"
	"fmt"
	"strings"
)

// validatePattern checks a subscription pattern. Patterns are dot-separated
// segments; "*" matches exactly one segment and "#" matches zero or more
// trailing segments (it must be the last segment).
func validatePattern(pattern string) error {
	if pattern == "" {
		return errors.New("eventbus: empty topic pattern")
	}
	parts := strings.Split(pattern, ".")
	for i, seg := range parts {
		if seg == "" {
			return fmt.Errorf("eventbus: topic pattern %q contains an empty segment", pattern)
		}
		switch seg {
		case "*":
		case "#":
			if i != len(parts)-1 {
				return fmt.Errorf("eventbus: wildcard '#' must be the last segment of pattern %q", pattern)
			}
		default:
			if strings.ContainsAny(seg, "*#") {
				return fmt.Errorf("eventbus: invalid wildcard segment %q in pattern %q", seg, pattern)
			}
		}
	}
	return nil
}

// validateTopic checks a concrete publish topic. Wildcards are only meaningful
// in subscription patterns, never in published topics.
func validateTopic(topic string) error {
	if topic == "" {
		return errors.New("eventbus: empty topic")
	}
	if strings.ContainsAny(topic, "*#") {
		return fmt.Errorf("eventbus: publish topic %q must not contain wildcards", topic)
	}
	if strings.Contains(topic, "..") || strings.HasPrefix(topic, ".") || strings.HasSuffix(topic, ".") {
		return fmt.Errorf("eventbus: publish topic %q contains an empty segment", topic)
	}
	return nil
}

// matchTopic reports whether topic matches pattern. Both inputs are expected to
// be valid; malformed patterns simply do not match.
func matchTopic(pattern, topic string) bool {
	if pattern == "" || topic == "" {
		return false
	}
	if pattern == topic {
		return true
	}
	if pattern == "#" {
		return true
	}
	ps := strings.Split(pattern, ".")
	ts := strings.Split(topic, ".")
	for i, seg := range ps {
		if seg == "#" {
			return i == len(ps)-1
		}
		if i >= len(ts) {
			return false
		}
		if seg == "*" {
			continue
		}
		if seg != ts[i] {
			return false
		}
	}
	return len(ps) == len(ts)
}
