# SMM panel API client for Go

[![Go Reference](https://pkg.go.dev/badge/github.com/rentsmmpanels/smm-panel-api-go.svg)](https://pkg.go.dev/github.com/rentsmmpanels/smm-panel-api-go)

A small Go client for the standard SMM panel API, often called API v2, which most SMM panels share: one URL, an API key and an `action`, sent as a POST form. It uses only the standard library.

## Install

```
go get github.com/rentsmmpanels/smm-panel-api-go
```

## Use

```go
import (
	"context"
	"fmt"
	"log"

	smmpanel "github.com/rentsmmpanels/smm-panel-api-go"
)

func main() {
	api := smmpanel.New("https://yourpanel.com/api/v2", "YOUR_API_KEY")
	ctx := context.Background()

	balance, err := api.Balance(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(balance.Balance, balance.Currency)

	id, err := api.Add(ctx, smmpanel.Order{Service: 1, Link: "https://instagram.com/example", Quantity: 1000})
	if err != nil {
		log.Fatal(err)
	}
	status, _ := api.Status(ctx, id)
	fmt.Println(status.Status, status.Remains)
}
```

## Methods

| Method | API action | Returns |
| --- | --- | --- |
| `Services(ctx)` | `services` | `[]Service` |
| `Balance(ctx)` | `balance` | `Balance` |
| `Add(ctx, order)` | `add` | the order id |
| `Status(ctx, id)` | `status` | `OrderStatus` |
| `MultiStatus(ctx, ids)` | `status` | `map[string]OrderStatus`, up to 100 orders |
| `Refill(ctx, id)`, `MultiRefill(ctx, ids)` | `refill` | the refill id, `[]RefillResult` |
| `RefillStatus(ctx, id)`, `MultiRefillStatus(ctx, ids)` | `refill_status` | the status, `[]RefillState` |
| `Cancel(ctx, ids)` | `cancel` | `[]CancelResult` |
| `Call(ctx, action, params, &out)` | any action | your own type |

Panels often send numbers as strings, so fields such as `Rate`, `Balance` and `Remains` are of type `Text`, with `Float()` and `Int()` to read them as numbers. Flags such as `Refill` and `Cancel` accept `true`, `1` and `"1"`.

## Drip-feed and custom comments

```go
// Five runs of 100 views, one every 30 minutes
api.Add(ctx, smmpanel.Order{Service: 2, Link: videoURL, Quantity: 100, Runs: 5, Interval: 30})

// One comment per line; the number of lines is the quantity
api.Add(ctx, smmpanel.Order{Service: 7, Link: postURL, Comments: "Great post!\nLove this"})
```

Fields left at their zero value are not sent. Other fields from the API page of your panel go in `Order.Extra`.

## Errors

Every method returns a `*smmpanel.Error` when a request fails:

- the panel's own message, such as `Invalid API key` or `Incorrect request`. `Panel` is true, and nothing was created;
- `Unexpected answer (HTTP ...)` when the answer is not JSON, such as a maintenance page;
- `Connection failed: ...` when the panel cannot be reached or does not answer in time.

Read-only methods can be repeated after a temporary error. `Add` cannot: the panel may have created the order before the connection broke, so look at the orders page of your panel before you send it again, or you may pay twice.

```go
var apiErr *smmpanel.Error
if errors.As(err, &apiErr) && apiErr.Temporary() {
	// a connection problem or a maintenance page: Services, Balance and Status can be retried
}
```

## Tests

`go test ./...` runs every method against a fake panel. It needs no network and no API key.

## See also

- The same client for PHP, Python and Node.js: [rentsmmpanels/smm-panel-api](https://github.com/rentsmmpanels/smm-panel-api), with docs at [smm-panel-api.readthedocs.io](https://smm-panel-api.readthedocs.io/)
- Made by [Rentsmmpanels](https://rentsmmpanels.com/): rent a ready SMM panel on your own domain, or try the [demo panel](https://rentsmmpanels.com/demo).

## License

MIT
