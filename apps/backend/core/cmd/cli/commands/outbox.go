package commands

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/skeletg/skelet/apps/backend/core/internal/audit"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/outbox"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/dbconn"
)

var OutboxCmd = &cobra.Command{
	Use:   "outbox",
	Short: "The event outbox - list the events that ran out of attempts, or queue one again",
}

var outboxDeadLimit int

var outboxDeadCmd = &cobra.Command{
	Use:   "dead",
	Short: "The events whose subscribers kept failing, most recently dead first, with what was last said of each",
	Long: `Lists the outbox events that ran out of attempts and are kept as dead. An event stays
on this list, undelivered, until it is queued again or 90 days have passed.

  skelet cli outbox dead
  skelet cli outbox dead --limit 20`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		box, _, closeFn, err := outboxDeps()
		if err != nil {
			return err
		}
		defer closeFn()
		return outboxDead(cmd.Context(), cmd.OutOrStdout(), box, outboxDeadLimit)
	},
}

var outboxRetryCmd = &cobra.Command{
	Use:   "retry <id>",
	Short: "Queue a dead event again - the app's relay claims it on its next pass, with its attempts reset",
	Long: `Puts a dead event back in the queue, due now. The running app or worker dispatches it
to its subscribers as it does any replay, and it gets its full number of attempts again.
Fix what made it fail first: an event queued again into the same failure dies again.

The requeue is written to the audit log, with the CLI as its actor.

  skelet cli outbox retry 019412f0-6c1e-7c3a-9d2b-0f6f2a1c5e44`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		box, trail, closeFn, err := outboxDeps()
		if err != nil {
			return err
		}
		defer closeFn()
		return outboxRetry(cmd.Context(), cmd.OutOrStdout(), box, trail, args[0])
	},
}

func init() {
	outboxDeadCmd.Flags().IntVar(&outboxDeadLimit, "limit", 0, "how many to list (default 100, at most 500)")
	OutboxCmd.AddCommand(outboxDeadCmd)
	OutboxCmd.AddCommand(outboxRetryCmd)
}

func outboxDeps() (*outbox.Outbox, *audit.Service, func(), error) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return nil, nil, nil, fmt.Errorf("DATABASE_URL is not set")
	}
	conn, err := dbconn.Connect(databaseURL)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("connect to database: %w", err)
	}
	queries := db.New(conn)
	// No bus: this process lists and requeues, and never dispatches
	return outbox.New(queries, nil), audit.NewService(queries), func() { conn.Close() }, nil
}

func outboxDead(ctx context.Context, out io.Writer, box *outbox.Outbox, limit int) error {
	dead, err := box.ListDead(ctx, limit)
	if err != nil {
		return err
	}
	if len(dead) == 0 {
		_, err := fmt.Fprintln(out, "no dead events")
		return err
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tEVENT\tWRITTEN\tDIED\tATTEMPTS\tREQUEST\tLAST ERROR")
	for _, e := range dead {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", e.ID, e.EventType, e.CreatedAt.UTC().Format(time.RFC3339), e.DiedAt.UTC().Format(time.RFC3339),
			e.Attempts, orDash(e.RequestID), oneLine(e.LastError))
	}
	return w.Flush()
}

func outboxRetry(ctx context.Context, out io.Writer, box *outbox.Outbox, trail *audit.Service, arg string) error {
	id, err := uuid.Parse(arg)
	if err != nil {
		return apperr.Invalidf("%q is not an event id - `skelet cli outbox dead` lists them", arg)
	}
	started := time.Now()
	eventType, err := box.Requeue(ctx, id)
	// Written whether or not it went through: a refused requeue was still somebody at a terminal trying to run an event again
	detail := map[string]any{"id": id.String(), "via": "cli"}
	if eventType != "" {
		detail["event_type"] = eventType
	}
	trail.Record(ctx, audit.Entry{
		AdminEmail: "cli", Action: "retryDeadOutboxEvent", Detail: detail,
		Success: err == nil, DurationMS: time.Since(started).Milliseconds(),
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s (%s) is queued again - the relay claims it on its next pass\n", id, eventType)
	return err
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// An error is one line in a table: its line breaks become spaces, and a long one is cut where the terminal would wrap it away
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	const most = 160
	if len(s) > most {
		cut := most
		for cut > 0 && !utf8.ValidString(s[:cut]) {
			cut--
		}
		return s[:cut] + "..."
	}
	return s
}
