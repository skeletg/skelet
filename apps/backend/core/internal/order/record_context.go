package order

import (
	"context"
	"time"
)

// How long the record of a gateway's answer is given once the answer is in
const gatewayRecordTimeout = 10 * time.Second

// RecordContext is the context a payment gateway's answer is written on: ctx's values - the request's id, its scope, its trace - without its cancellation or its deadline, and ten seconds of its own.
// By the time a gateway answers it has held, taken or returned the money, whatever became of the request that asked: the shopper closed the tab, the operation ran past its deadline.
// A ledger that does not say so refuses the capture against an authorization it never recorded, or refunds a second time. The gateway call itself stays on the request's context;
// only what is written after it runs on this one
func RecordContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), gatewayRecordTimeout)
}
