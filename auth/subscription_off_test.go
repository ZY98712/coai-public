package auth

import (
	"chat/channel"
	"testing"
	"time"
)

// Subscriptions are switched off: even with plans enabled in the saved
// settings and an unexpired subscription, the user is a normal user who
// pays with points.
func TestSubscriptionsAreSwitchedOff(t *testing.T) {
	old := channel.PlanInstance
	t.Cleanup(func() { channel.PlanInstance = old })
	channel.PlanInstance = &channel.PlanManager{Enabled: true, Plans: []channel.Plan{
		{Level: 1, Price: 10, Items: []channel.PlanItem{{Id: "gpt", Value: -1, Models: []string{"gpt-5.5"}}}},
	}}

	if channel.PlanInstance.IsEnabled() || len(channel.PlanInstance.GetPlans()) != 0 {
		t.Fatal("plans should be switched off")
	}
	future := time.Now().Add(30 * 24 * time.Hour)
	user := &User{ID: 7, Username: "old-subscriber", Subscription: &future, Level: 1}
	if user.IsSubscribe(nil) || user.GetSubscriptionLevel(nil) != 0 {
		t.Fatal("an old subscription must not count")
	}
	if HandleSubscriptionUsage(nil, nil, user, "gpt-5.5") {
		t.Fatal("requests must not be covered by a plan")
	}
	if err := BuySubscription(nil, nil, user, 1, 1); err == nil {
		t.Fatal("buying a plan must be refused")
	}
}
