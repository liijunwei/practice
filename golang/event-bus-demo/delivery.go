package eventbus

// Delivery is one attempt to deliver one Event to one Subscription. It is an
// immutable value: Attempt belongs to the relationship between an event, a
// subscription and a moment, not to the event fact itself.
type Delivery struct {
	Event
	Attempt          int
	SubscriptionID   string
	SubscriptionName string
}

// WithAttempt returns a copy with a different attempt number.
func (d Delivery) WithAttempt(attempt int) Delivery {
	assert(attempt >= 0, "Delivery.WithAttempt: negative attempt")
	d.Attempt = attempt
	return d
}

// WithSubscription returns a copy attributed to another subscription.
func (d Delivery) WithSubscription(id, name string) Delivery {
	assert(id != "", "Delivery.WithSubscription: empty subscription id")
	assert(name != "", "Delivery.WithSubscription: empty subscription name")
	d.SubscriptionID = id
	d.SubscriptionName = name
	return d
}
