package graphqlx

import (
	"context"
	"errors"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
)

// ErrOperationDeadline is the cause of a context Deadline ended, so anything that asks context.Cause can tell the operation's own limit from a deadline somebody else set further in
var ErrOperationDeadline = errors.New("graphql operation ran past its deadline") //apperr:unclassified the cause of a context, never returned - what a resolver returns is the context's own error, which the presenter answers as TIMEOUT

// Deadline gives every query and mutation a limit: def, or the longest of perField among the root fields the operation selects when that is longer.
// The context it derives is the one the resolvers run on, so a statement or an outbound call waiting when the time runs out is cancelled, and what its resolver returns is answered TIMEOUT by the presenter.
// A subscription has no end to wait for and passes through, and so does everything when def is zero or less - which is how an operator turns the limit off
func Deadline(def time.Duration, perField map[string]time.Duration) graphql.OperationMiddleware {
	return func(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
		if def <= 0 || !graphql.HasOperationContext(ctx) { // GetOperationContext panics without one
			return next(ctx)
		}
		oc := graphql.GetOperationContext(ctx)
		if oc.Operation == nil || oc.Operation.Operation == ast.Subscription {
			return next(ctx)
		}
		limit := def
		var fragments ast.FragmentDefinitionList
		if oc.Doc != nil {
			fragments = oc.Doc.Fragments
		}
		eachRootField(oc.Operation.SelectionSet, fragments, 0, func(name string) {
			if own, ok := perField[name]; ok && own > limit {
				limit = own
			}
		})
		bounded, cancel := context.WithTimeoutCause(ctx, limit, ErrOperationDeadline)
		// The response is built after this returns, on bounded, so cancel cannot be deferred here: the timer is let go when the request's own context ends, which net/http does as its handler returns
		context.AfterFunc(ctx, cancel)
		return next(bounded)
	}
}

// eachRootField names every field an operation selects at its root, through the fragments it spreads there. depth stops a document whose fragments spread each other
func eachRootField(sels ast.SelectionSet, fragments ast.FragmentDefinitionList, depth int, visit func(name string)) {
	if depth > 8 {
		return
	}
	for _, sel := range sels {
		switch s := sel.(type) {
		case *ast.Field:
			visit(s.Name)
		case *ast.InlineFragment:
			eachRootField(s.SelectionSet, fragments, depth+1, visit)
		case *ast.FragmentSpread:
			if def := fragments.ForName(s.Name); def != nil {
				eachRootField(def.SelectionSet, fragments, depth+1, visit)
			}
		}
	}
}
