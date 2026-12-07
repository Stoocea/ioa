package server

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/chainreactors/ioa/protocols"
)

func TestPrivateMessageIsAbsentFromSpaceGraph(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	defer store.Close()
	service := NewService(store, "test")
	nodes := []protocols.Node{}
	for _, name := range []string{"sender", "recipient", "observer"} {
		n, err := service.RegisterNode(ctx, protocols.NodeCreate{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		nodes = append(nodes, n)
	}
	space, err := service.CreateSpace(ctx, nodes[0].ID, protocols.SpaceCreate{Name: "private-test", Description: "sender"})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes[1:] {
		if _, err = service.CreateSpace(ctx, n.ID, protocols.SpaceCreate{Name: "private-test", Description: n.Name}); err != nil {
			t.Fatal(err)
		}
	}
	spaceEvents, unsubSpace := service.Hub().Subscribe(space.ID)
	defer unsubSpace()
	recipientEvents, unsubRecipient := service.Hub().SubscribeNode(nodes[1].ID)
	defer unsubRecipient()
	private, err := service.SendMessage(ctx, space.ID, nodes[0].ID, protocols.SendMessage{
		Visibility: "private", Content: map[string]any{"text": "private-body", "operation_id": "op-1"},
		Refs: &protocols.Ref{Nodes: []string{nodes[1].ID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if private.Visibility != "private" {
		t.Fatalf("visibility = %q", private.Visibility)
	}
	graph, err := service.ReadMessages(ctx, space.ID, nodes[2].ID, protocols.ReadOptions{All: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(graph) != 0 {
		t.Fatalf("space graph contains %d messages", len(graph))
	}
	inbox, err := service.GetInbox(ctx, nodes[1].ID, protocols.ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 1 || inbox[0].Content["text"] != "private-body" {
		t.Fatalf("recipient inbox = %#v", inbox)
	}
	for _, n := range []protocols.Node{nodes[0], nodes[2]} {
		got, e := service.GetInbox(ctx, n.ID, protocols.ReadOptions{})
		if e != nil {
			t.Fatal(e)
		}
		if len(got) != 0 {
			t.Fatalf("node %s received private message", n.ID)
		}
	}
	select {
	case <-recipientEvents:
	default:
		t.Fatal("recipient was not notified")
	}
	select {
	case event := <-spaceEvents:
		b, _ := json.Marshal(event)
		t.Fatalf("private message leaked to space SSE: %s", b)
	default:
	}
	retry, err := service.SendMessage(ctx, space.ID, nodes[0].ID, protocols.SendMessage{
		Visibility: "private", Content: map[string]any{"text": "private-body", "operation_id": "op-1"},
		Refs: &protocols.Ref{Nodes: []string{nodes[1].ID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if retry.ID != private.ID {
		t.Fatalf("retry id = %s, want %s", retry.ID, private.ID)
	}
}
