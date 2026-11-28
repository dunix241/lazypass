package vault

import "context"

// operationContext propagates explicit cancellation across prompted retries.
func operationContext(parent, request context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	if request.Err() != nil {
		cancel()
	}
	unregister := context.AfterFunc(request, cancel)
	return ctx, func() { unregister(); cancel() }
}
