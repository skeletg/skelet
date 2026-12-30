package graphqlx

import (
	"context"

	"github.com/99designs/gqlgen/graphql"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// LogScope adds the operation's name and type to the log scope before anything else runs, so every line logged while it is served - a resolver's, a service's, the presenter's error line - says which operation it was for. An operation the client did not name logs its type alone
func LogScope() graphql.OperationMiddleware {
	return func(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
		if !graphql.HasOperationContext(ctx) { // GetOperationContext panics without one
			return next(ctx)
		}
		oc := graphql.GetOperationContext(ctx)
		name, kind := oc.OperationName, ""
		if oc.Operation != nil {
			kind = string(oc.Operation.Operation)
			if name == "" {
				name = oc.Operation.Name
			}
		}
		return next(applog.With(ctx, "gql_op", name, "gql_type", kind))
	}
}
