package smmpanel_test

import (
	"context"
	"errors"
	"fmt"
	"log"

	smmpanel "github.com/rentsmmpanels/smm-panel-api-go"
)

func Example() {
	api := smmpanel.New("https://yourpanel.com/api/v2", "YOUR_API_KEY")
	ctx := context.Background()

	balance, err := api.Balance(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Balance:", balance.Balance, balance.Currency)

	id, err := api.Add(ctx, smmpanel.Order{Service: 1, Link: "https://instagram.com/example", Quantity: 1000})
	if err != nil {
		log.Fatal(err)
	}
	status, err := api.Status(ctx, id)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Order", id, "is", status.Status)
}

// A drip-feed order: five runs of 100 views, one every 30 minutes.
func ExampleClient_Add_dripFeed() {
	api := smmpanel.New("https://yourpanel.com/api/v2", "YOUR_API_KEY")
	id, err := api.Add(context.Background(), smmpanel.Order{
		Service:  2,
		Link:     "https://youtu.be/example",
		Quantity: 100,
		Runs:     5,
		Interval: 30,
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Order", id)
}

// Read-only methods can be repeated after a connection error or a maintenance page.
func ExampleError_Temporary() {
	api := smmpanel.New("https://yourpanel.com/api/v2", "YOUR_API_KEY")
	services, err := api.Services(context.Background())
	var apiErr *smmpanel.Error
	if errors.As(err, &apiErr) && apiErr.Temporary() {
		// Wait a little and call Services again.
	}
	for _, s := range services {
		rate, _ := s.Rate.Float()
		fmt.Printf("%s %s: $%.2f per 1000\n", s.Service, s.Name, rate)
	}
}
