package vault

import "context"

type expectedObjectKey struct{}
type expectedScopeKey struct{}

func WithExpectedScope(ctx context.Context, scope string) context.Context {
	return context.WithValue(ctx, expectedScopeKey{}, scope)
}

func ExpectedScope(ctx context.Context) string {
	scope, _ := ctx.Value(expectedScopeKey{}).(string)
	return scope
}

func CheckExpectedScope(ctx context.Context, actual string) error {
	if expected := ExpectedScope(ctx); expected != "" && expected != actual {
		return ErrConflict
	}
	return nil
}

// WithExpectedObject binds a path-based provider call to an already captured
// object. Providers check this while holding their native mutation lock.
func WithExpectedObject(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, expectedObjectKey{}, id)
}

func CheckExpectedObject(ctx context.Context, actual string) error {
	if expected, _ := ctx.Value(expectedObjectKey{}).(string); expected != "" && expected != actual {
		return ErrConflict
	}
	return nil
}
