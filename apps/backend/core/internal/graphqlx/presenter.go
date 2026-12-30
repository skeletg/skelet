package graphqlx

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"strconv"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/httpx"
)

// What the front surface returns when ClassInternal is in play - a frozen string, so an attacker can't fingerprint Go internals by diffing error messages
const genericInternalMessage = "internal error"

// A surface-tailored gqlgen ErrorPresenterFunc - it resolves the error's Code and Class, mapping unknown to ClassInternal so nothing leaks as Unknown, stamps extensions {code, class, request_id} plus op and origin on admin only, scrubs the message for ClassInternal on front, and logs every error as one structured line
// That line is logged with the context, so it also carries what the scope knows: the request id, the operation's name and type, the caller's kind and id, the channel, the trace
func Presenter(s Surface, opts ...Option) graphql.ErrorPresenterFunc {
	cfg := resolveOptions(opts)
	return func(ctx context.Context, err error) *gqlerror.Error {
		gqlErr := graphql.DefaultErrorPresenter(ctx, err)
		if gqlErr == nil {
			return nil
		}

		// What the error is: its own class, or what the context and the dependency seams say of one that has none - a deadline that passed, a caller who left, an outage
		verdict := apperr.Resolve(ctx, err)
		code, class := verdict.Code, verdict.Class
		if class == apperr.ClassUnknown && errors.Is(err, sql.ErrNoRows) {
			// an unmapped ErrNoRows is a lookup miss, not a server fault - repos that map it to a domain
			// sentinel take precedence via ClassOf above, this is the net under the ones that don't
			class = apperr.ClassNotFound
			if code == "" {
				code = "NOT_FOUND"
			}
		}
		if class == apperr.ClassUnknown {
			if refused, pc := protocolRefusal(ctx, err); refused {
				class = apperr.ClassValidation
				if code == "" {
					code = pc
				}
			}
		}
		if class == apperr.ClassUnknown {
			class = apperr.ClassInternal
		}
		if code == "" && class == apperr.ClassInternal {
			code = "INTERNAL"
		}

		var op, origin string
		if ae := verdict.Err; ae != nil {
			op = ae.Op
			if file, line := ae.Source(); line > 0 {
				origin = filepath.Base(file) + ":" + strconv.Itoa(line)
			}
		}
		// What the log and the reporter call the operation: the service method that annotated the error, else the resolver it came out of - a fault with no name at all cannot be searched for. The admin's extensions.op stays the service method alone
		logOp := op
		if logOp == "" {
			if fc := graphql.GetFieldContext(ctx); fc != nil && fc.Field.Field != nil {
				logOp = fc.Object + "." + fc.Field.Name
			}
		}

		if gqlErr.Extensions == nil {
			gqlErr.Extensions = make(map[string]any, 5)
		}
		if code != "" {
			gqlErr.Extensions["code"] = code
		}
		gqlErr.Extensions["class"] = class.String()
		if rid := httpx.RequestIDFromContext(ctx); rid != "" {
			gqlErr.Extensions["request_id"] = rid
		}

		// What an error says about itself beyond its code - the totals a refused placement would have charged, say.
		// The error's author chose them for the caller, so both surfaces get them, and none replaces a field set above
		// A rule that named the error has its own to add (an outage is retryable), over whatever the error underneath says
		var detailed interface{ ErrorExtensions() map[string]any }
		if named := verdict.Sentence() != ""; named {
			detailed = verdict.Err
		} else if !errors.As(err, &detailed) {
			detailed = nil
		}
		if detailed != nil {
			for k, v := range detailed.ErrorExtensions() {
				if _, taken := gqlErr.Extensions[k]; !taken {
					gqlErr.Extensions[k] = v
				}
			}
		}

		// Dev-only "why forbidden" details - the auth guards return a denial type implementing this anonymous interface, and probing it here keeps graphqlx free of an auth import
		if cfg.devDetails {
			var denial interface {
				DenialDetails() (slug, channelID, locale string)
			}
			if errors.As(err, &denial) {
				slug, channelID, locale := denial.DenialDetails()
				if slug != "" {
					gqlErr.Extensions["denied_permission"] = slug
				}
				if channelID != "" {
					gqlErr.Extensions["denied_channel_id"] = channelID
				}
				if locale != "" {
					gqlErr.Extensions["denied_locale"] = locale
				}
			}
		}

		// Captured BEFORE the front-surface scrub below, which rewrites gqlErr.Message in place - and gqlErr IS err, so logging err afterwards recorded the sanitised "internal error" and threw the cause away, leaving server faults undiagnosable from logs alone
		logMessage := apperr.Describe(err) // with any cause Because kept out of the message
		if sentence := verdict.Sentence(); sentence != "" {
			// A rule named it, so the caller reads the rule's sentence - "the request took too long" - and the log keeps the error it was said of
			logMessage = apperr.Describe(verdict.Err)
			gqlErr.Message = sentence
		}

		switch s {
		case SurfaceAdmin:
			if op != "" {
				gqlErr.Extensions["op"] = op
			}
			if origin != "" {
				gqlErr.Extensions["origin"] = origin
			}
		case SurfaceFront:
			// Scrub the message for server-side faults so we don't leak "pq: connection refused" or similar - validation, not-found and conflict messages are caller-actionable and stay verbatim
			if class == apperr.ClassInternal || class == apperr.ClassUnavailable {
				gqlErr.Message = genericInternalMessage
			}
		}

		// An operation cut as a whole - by its deadline, or by a caller who left - fails every field still running. Each is answered, and the operation says so once (Summary)
		if cut := cutsOf(ctx); cut != nil && (verdict.Abandoned || code == apperr.CodeTimeout) {
			cut.add(verdict, logOp, origin, gqlErr.Path.String(), logMessage)
			return gqlErr
		}

		attrs := []any{
			"surface", s.String(),
			"code", code,
			"class", class.String(),
			"op", logOp,
			"origin", origin,
			"path", gqlErr.Path.String(),
			"err", logMessage,
		}
		if verdict.Dependency != "" { // which dependency was down, so one outage reads as one thing whichever call met it
			attrs = append(attrs, "dependency", string(verdict.Dependency))
		}
		if fault, ok := applog.FaultFor(ctx, err); ok { // the query behind this error, when one failed: its name and the repository line that issued it
			attrs = append(attrs, "db_query", fault.Query, "db_origin", fault.Origin)
		}
		if applog.Value(ctx, "caller_kind") == "" { // nobody signed in is an answer too, and it is the one an operator filters on when a public form is being hammered
			attrs = append(attrs, "caller_kind", "anonymous")
		}
		if verdict.Abandoned { // nobody is there to read the answer, and nothing is wrong with the server
			slog.InfoContext(ctx, "request abandoned", attrs...)
			return gqlErr
		}

		// Error level ONLY for server faults - the slog-to-Sentry bridge forwards every Error record, so logging validation/conflict at Error shipped each shopper typo to Sentry through the side door the class-gated reporter below exists to close
		logLevel := slog.LevelWarn
		if class == apperr.ClassInternal || class == apperr.ClassUnavailable {
			logLevel = slog.LevelError
		}
		slog.Default().Log(ctx, logLevel, "graphql error", attrs...)

		// External reporter only for server-side faults - validation, not-found and conflict are caller-correctable and would just spam the dedup index - The reporter may be nil when no aggregator is configured
		if cfg.reporter != nil && (class == apperr.ClassInternal || class == apperr.ClassUnavailable) {
			cfg.reporter.CaptureAppError(ctx, reportable(verdict, err, class, logOp))
		}

		return gqlErr
	}
}

// gqlgen's own refusals - a parse or validation failure, an unknown persisted-query hash, a query over the complexity limit - describe the caller's request, so they must not read as "internal error", and a client retrying a persisted query keys on their code
// They are raised before any field runs, which is what tells them apart from a gqlerror a resolver built
func protocolRefusal(ctx context.Context, err error) (bool, string) {
	var ge *gqlerror.Error
	if !errors.As(err, &ge) || graphql.GetFieldContext(ctx) != nil {
		return false, ""
	}
	c, _ := ge.Extensions["code"].(string)
	return true, c
}

// What the reporter is handed: the classified error when there is one, else the error wrapped with the class it resolved to - the reporter pivots on Class when it computes a fingerprint
func reportable(verdict apperr.Verdict, err error, class apperr.Class, logOp string) *apperr.Error {
	if verdict.Err != nil {
		return verdict.Err
	}
	return apperr.WrapClass(err, class, logOp)
}
