package flow

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type countingNode struct {
	n      *int
	during func()
}

func (countingNode) Type() string { return "count" }
func (c countingNode) Execute(context.Context, Node, FlowRun) {
	*c.n++
	if c.during != nil {
		c.during()
	}
}

func countingFlow(repo *fakeRepo, trigger string) Flow {
	f, _ := repo.Create(context.Background(), Flow{
		ChannelID: uuid.New(), Name: "T", TriggerType: trigger, Status: StatusActive,
		Graph: Graph{
			Nodes: []Node{{ID: "t", Type: NodeTrigger}, {ID: "c", Type: "count"}},
			Edges: []Edge{{ID: "e", Source: "t", Target: "c"}},
		},
	})
	return f
}

// Makes a flow the mail of its moment: transactional, with a send-email step after its last one
func asTheMomentsMail(repo *fakeRepo, f Flow) Flow {
	last := f.Graph.Nodes[len(f.Graph.Nodes)-1].ID
	f.Graph.Nodes = append(f.Graph.Nodes, Node{ID: "mail", Type: NodeSendEmail, Data: NodeData{Subject: "Hi"}})
	f.Graph.Edges = append(f.Graph.Edges, Edge{ID: "to-mail", Source: last, Target: "mail"})
	f.TriggerConfig = json.RawMessage(`{"transactional":true}`)
	repo.flows[f.ID] = f
	return f
}

func TestASyncRunIsAdvancedByExactlyOnePath(t *testing.T) {
	repo := newClaimRepo()
	svc := mailingService(repo, &mailbox{}, &sendLog{})
	sends := 0
	var tickErr error
	svc.RegisterNode(countingNode{n: &sends, during: func() {
		if sends == 1 {
			tickErr = svc.ProcessRuns(context.Background())
		}
	}})
	f := asTheMomentsMail(repo.fakeRepo, countingFlow(repo.fakeRepo, TriggerPasswordReset))

	n, err := svc.EnrollMoment(context.Background(), f.TriggerType, f.ChannelID, uuid.New(), "", nil, "password_reset:x")
	if err != nil || n != 1 {
		t.Fatalf("enroll = %d, %v, want 1 and no error", n, err)
	}
	if tickErr != nil {
		t.Fatalf("tick: %v", tickErr)
	}
	if sends != 1 {
		t.Fatalf("the email step ran %d times, want 1 - the engine claimed a run the inline advance held", sends)
	}
	for _, run := range repo.runs {
		if run.Status != RunCompleted {
			t.Fatalf("run is %q, want completed by the inline advance", run.Status)
		}
	}
}

func TestEnrollCountsOnlyTheFlowsThatTookTheMoment(t *testing.T) {
	ctx := context.Background()
	cust := uuid.New()

	t.Run("a live run from an earlier order does not take the next one", func(t *testing.T) {
		repo := newFakeRepo()
		f := mkFlow(repo, []Node{{ID: "t", Type: NodeTrigger}, {ID: "w", Type: NodeWait, Data: NodeData{DelaySeconds: 3600}}},
			[]Edge{{ID: "e", Source: "t", Target: "w"}})
		f = asTheMomentsMail(repo, f)
		svc := &Service{repo: repo}
		first := "order_placed:" + uuid.NewString()
		if n, err := svc.EnrollMoment(ctx, f.TriggerType, f.ChannelID, cust, "", nil, first); n != 1 || err != nil {
			t.Fatalf("first order = %d, %v, want 1", n, err)
		}
		if n, err := svc.EnrollMoment(ctx, f.TriggerType, f.ChannelID, cust, "", nil, "order_placed:"+uuid.NewString()); n != 0 || err != nil {
			t.Fatalf("second order = %d, %v, want 0 so core sends its receipt", n, err)
		}
		if n, err := svc.EnrollMoment(ctx, f.TriggerType, f.ChannelID, cust, "", nil, first); n != 1 || err != nil {
			t.Fatalf("replay of the first order = %d, %v, want 1 - its run is still live and still owns it", n, err)
		}
	})

	// The run is started all the same - what changes is who sends the moment's mail
	for name, tc := range map[string]struct {
		transactional bool
		nodes         []Node
		edges         []Edge
		want          int
	}{
		"a marketing flow leaves the receipt to core": {false,
			[]Node{{ID: "t", Type: NodeTrigger}, {ID: "m", Type: NodeSendEmail}}, []Edge{{ID: "e", Source: "t", Target: "m"}}, 0},
		"a transactional flow that mails takes it": {true,
			[]Node{{ID: "t", Type: NodeTrigger}, {ID: "w", Type: NodeWait}, {ID: "m", Type: NodeSendEmail}},
			[]Edge{{ID: "e1", Source: "t", Target: "w"}, {ID: "e2", Source: "w", Target: "m"}}, 1},
		"a transactional flow with no email step does not": {true,
			[]Node{{ID: "t", Type: NodeTrigger}, {ID: "w", Type: NodeWait}}, []Edge{{ID: "e", Source: "t", Target: "w"}}, 0},
		"nor one whose split has a side that sends nothing": {true,
			[]Node{{ID: "t", Type: NodeTrigger}, {ID: "s", Type: NodeSplit}, {ID: "m", Type: NodeSendEmail}, {ID: "w", Type: NodeWait}},
			[]Edge{{ID: "e1", Source: "t", Target: "s"}, {ID: "e2", Source: "s", SourceHandle: "yes", Target: "m"}, {ID: "e3", Source: "s", SourceHandle: "no", Target: "w"}}, 0},
		"nor one whose split has a side that goes nowhere": {true,
			[]Node{{ID: "t", Type: NodeTrigger}, {ID: "s", Type: NodeSplit}, {ID: "m", Type: NodeSendEmail}},
			[]Edge{{ID: "e1", Source: "t", Target: "s"}, {ID: "e2", Source: "s", SourceHandle: "yes", Target: "m"}}, 0},
		"a split that mails on both sides takes it": {true,
			[]Node{{ID: "t", Type: NodeTrigger}, {ID: "s", Type: NodeSplit}, {ID: "m", Type: NodeSendEmail}, {ID: "m2", Type: NodeSendEmail}},
			[]Edge{{ID: "e1", Source: "t", Target: "s"}, {ID: "e2", Source: "s", SourceHandle: "yes", Target: "m"}, {ID: "e3", Source: "s", SourceHandle: "no", Target: "m2"}}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newFakeRepo()
			f := mkFlow(repo, tc.nodes, tc.edges)
			if tc.transactional {
				f.TriggerConfig = json.RawMessage(`{"transactional":true}`)
				repo.flows[f.ID] = f
			}
			svc := &Service{repo: repo}
			key := "order_placed:" + uuid.NewString()
			for _, ask := range []string{"first ask", "repeat"} {
				if n, err := svc.EnrollMoment(ctx, f.TriggerType, f.ChannelID, uuid.Nil, "guest@example.test", nil, key); n != tc.want || err != nil {
					t.Fatalf("%s = %d, %v, want %d", ask, n, err, tc.want)
				}
			}
			if len(repo.runs) != 1 {
				t.Fatalf("%d runs, want the flow's one either way", len(repo.runs))
			}
		})
	}

	// Back in stock, an abandoned cart: nothing has to arrive, and the caller's own notice would be a second copy of the flow's
	t.Run("a marketing flow takes a moment that is marketing's", func(t *testing.T) {
		repo := newFakeRepo()
		f := mkFlow(repo, []Node{{ID: "t", Type: NodeTrigger}, {ID: "w", Type: NodeWait, Data: NodeData{DelaySeconds: 3600}}},
			[]Edge{{ID: "e", Source: "t", Target: "w"}})
		f.TriggerType = TriggerBackInStock
		repo.flows[f.ID] = f
		svc := &Service{repo: repo}
		if n, err := svc.EnrollMoment(ctx, f.TriggerType, f.ChannelID, cust, "", nil, ""); n != 1 || err != nil {
			t.Fatalf("back in stock = %d, %v, want 1", n, err)
		}
	})

	t.Run("a filtered-out flow does not take it", func(t *testing.T) {
		repo := newFakeRepo()
		f := mkFlow(repo, []Node{{ID: "t", Type: NodeTrigger}, {ID: "n", Type: NodeAddSegment}}, []Edge{{ID: "e", Source: "t", Target: "n"}})
		f.TriggerConfig = json.RawMessage(`{"enrollmentFilter":{"kind":"lifecycle","lifecycle":["active"]}}`)
		repo.flows[f.ID] = f
		svc := &Service{repo: repo}
		if n, err := svc.EnrollMoment(ctx, f.TriggerType, f.ChannelID, uuid.Nil, "guest@example.test", nil, "order_placed:"+uuid.NewString()); n != 0 || err != nil {
			t.Fatalf("filtered guest = %d, %v, want 0", n, err)
		}
	})

	t.Run("a store failure is an error, not a zero", func(t *testing.T) {
		repo := newFakeRepo()
		f := mkFlow(repo, []Node{{ID: "t", Type: NodeTrigger}, {ID: "n", Type: NodeAddSegment}}, []Edge{{ID: "e", Source: "t", Target: "n"}})
		repo.createErr = errors.New("db down")
		svc := &Service{repo: repo}
		if _, err := svc.EnrollMoment(ctx, f.TriggerType, f.ChannelID, cust, "", nil, "order_placed:"+uuid.NewString()); err == nil {
			t.Fatal("a failed insert answered without an error, so the caller would neither send nor retry")
		}
	})
}
