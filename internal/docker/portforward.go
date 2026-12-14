package docker

import (
	"context"
	"log"
	"sync"
)

type Forwarder interface {
	ForwardPort(ctx context.Context, hostBind string, hostPort, guestPort int) error
	CancelPort(ctx context.Context, hostBind string, hostPort, guestPort int) error
}

type PortManager struct {
	client    *Client
	forwarder Forwarder
	logger    *log.Logger

	mu     sync.Mutex
	active map[string][]PortBinding
}

func NewPortManager(client *Client, forwarder Forwarder, logger *log.Logger) *PortManager {
	if logger == nil {
		logger = log.Default()
	}
	return &PortManager{
		client:    client,
		forwarder: forwarder,
		logger:    logger,
		active:    make(map[string][]PortBinding),
	}
}

func (pm *PortManager) Reconcile(ctx context.Context) error {
	running, err := pm.client.ListRunningContainers(ctx)
	if err != nil {
		return err
	}
	for id, bindings := range running {
		pm.ApplyStart(ctx, id, bindings)
	}
	return nil
}

func (pm *PortManager) Resync(ctx context.Context) {
	pm.mu.Lock()
	snapshot := make(map[string][]PortBinding, len(pm.active))
	for id, list := range pm.active {
		cp := make([]PortBinding, len(list))
		copy(cp, list)
		snapshot[id] = cp
	}
	pm.mu.Unlock()

	for id, list := range snapshot {
		for _, b := range list {
			if err := pm.forwarder.ForwardPort(ctx, b.HostBind, b.HostPort, b.GuestPort); err != nil {
				pm.logger.Printf("resync forward %s (%s:%d): %v", shortID(id), b.HostBind, b.HostPort, err)
			}
		}
	}
}

func (pm *PortManager) HandleEvent(ctx context.Context, ev Event) {
	switch ev.Action {
	case "start":
		bindings, err := pm.client.InspectContainerPorts(ctx, ev.Actor.ID)
		if err != nil {
			pm.logger.Printf("inspect %s: %v", shortID(ev.Actor.ID), err)
			return
		}
		pm.ApplyStart(ctx, ev.Actor.ID, bindings)
	case "die", "stop":
		pm.ApplyStop(ctx, ev.Actor.ID)
	}
}

func (pm *PortManager) ApplyStart(ctx context.Context, containerID string, bindings []PortBinding) {
	if len(bindings) == 0 {
		return
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()

	var applied []PortBinding
	for _, b := range bindings {
		if err := pm.forwarder.ForwardPort(ctx, b.HostBind, b.HostPort, b.GuestPort); err != nil {
			pm.logger.Printf("forward %s (%s:%d -> %d): %v", shortID(containerID), b.HostBind, b.HostPort, b.GuestPort, err)
			continue
		}
		pm.logger.Printf("forwarded %s:%d for container %s", b.HostBind, b.HostPort, shortID(containerID))
		applied = append(applied, b)
	}
	if len(applied) > 0 {
		pm.active[containerID] = applied
	}
}

func (pm *PortManager) ApplyStop(ctx context.Context, containerID string) {
	pm.mu.Lock()
	bindings, ok := pm.active[containerID]
	delete(pm.active, containerID)
	pm.mu.Unlock()
	if !ok {
		return
	}
	for _, b := range bindings {
		if err := pm.forwarder.CancelPort(ctx, b.HostBind, b.HostPort, b.GuestPort); err != nil {
			pm.logger.Printf("cancel forward %s (%s:%d): %v", shortID(containerID), b.HostBind, b.HostPort, err)
			continue
		}
		pm.logger.Printf("cancelled %s:%d for container %s", b.HostBind, b.HostPort, shortID(containerID))
	}
}

func (pm *PortManager) CancelAll(ctx context.Context) {
	pm.mu.Lock()
	ids := make([]string, 0, len(pm.active))
	for id := range pm.active {
		ids = append(ids, id)
	}
	pm.mu.Unlock()
	for _, id := range ids {
		pm.ApplyStop(ctx, id)
	}
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}
