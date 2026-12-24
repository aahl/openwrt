package esphome

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
)

// Kind is the ESPHome entity type exposed by the registry.
type Kind int

const (
	KindSensor Kind = iota
	KindBinarySensor
	KindTextSensor
	KindButton
)

type ButtonHandler func(ctx context.Context) error

const (
	CategoryNone       = ""
	CategoryDiagnostic = "diagnostic"

	StateClassNone            = ""
	StateClassMeasurement     = "measurement"
	StateClassTotalIncreasing = "total_increasing"
)

// Entity describes a static ESPHome entity. Key must stay stable across
// restarts, otherwise Home Assistant creates duplicate entities.
type Entity struct {
	ID          string
	Key         uint32
	Kind        Kind
	Name        string
	Icon        string
	Unit        string
	DeviceClass string
	StateClass  string
	Accuracy    int32
	Category    string
}

// Value is the current state of an entity. Valid is false until the first
// successful collection; ESPHome receives missing_state=true in that case.
type Value struct {
	Valid  bool
	Number float32
	Text   string
	Bool   bool
}

// Update pairs an entity definition with a value snapshot.
type Update struct {
	Entity Entity
	Value  Value
}

// Registry stores entities and their latest values and invokes a hook after a
// value changes. It is safe for concurrent use.
type Registry struct {
	mu       sync.RWMutex
	order    []*Entity
	byID     map[string]*Entity
	byKey    map[uint32]*Entity
	values   map[string]Value
	handlers map[uint32]ButtonHandler
	onUpdate func()
}

func NewRegistry() *Registry {
	return &Registry{
		byID:     make(map[string]*Entity),
		byKey:    make(map[uint32]*Entity),
		values:   make(map[string]Value),
		handlers: make(map[uint32]ButtonHandler),
	}
}

// SetUpdateHook registers a callback invoked after a value changes. The hook
// is called without holding the registry lock.
func (r *Registry) SetUpdateHook(fn func()) {
	r.mu.Lock()
	r.onUpdate = fn
	r.mu.Unlock()
}

// Define registers an entity.
func (r *Registry) Define(e Entity) error {
	if e.ID == "" {
		return errors.New("entity ID must not be empty")
	}
	if e.Key == 0 {
		return fmt.Errorf("entity %q has zero key", e.ID)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byID[e.ID]; exists {
		return fmt.Errorf("entity ID %q already defined", e.ID)
	}
	if _, exists := r.byKey[e.Key]; exists {
		return fmt.Errorf("entity key %d already defined", e.Key)
	}
	copy := e
	r.byID[e.ID] = &copy
	r.byKey[e.Key] = &copy
	r.order = append(r.order, &copy)
	return nil
}

// Entities returns all defined entities in registration order.
func (r *Registry) Entities() []Entity {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Entity, 0, len(r.order))
	for _, e := range r.order {
		out = append(out, *e)
	}
	return out
}

// Snapshot returns all entity values in registration order.
func (r *Registry) Snapshot() []Update {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Update, 0, len(r.order))
	for _, e := range r.order {
		out = append(out, Update{Entity: *e, Value: r.values[e.ID]})
	}
	return out
}

func (r *Registry) lookupLocked(id string, kind Kind) (*Entity, error) {
	e, ok := r.byID[id]
	if !ok {
		return nil, fmt.Errorf("unknown entity %q", id)
	}
	if e.Kind != kind {
		return nil, fmt.Errorf("entity %q has wrong kind", id)
	}
	return e, nil
}

// SetButtonHandler registers the callback invoked when a button entity is
// pressed. It returns an error if the entity is not a button.
func (r *Registry) SetButtonHandler(id string, fn ButtonHandler) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, err := r.lookupLocked(id, KindButton)
	if err != nil {
		return err
	}
	r.handlers[e.Key] = fn
	return nil
}

// ButtonHandler returns the callback registered for a button key.
func (r *Registry) ButtonHandler(key uint32) (ButtonHandler, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	fn, ok := r.handlers[key]
	return fn, ok
}

// SetNumber updates a numeric sensor.
func (r *Registry) SetNumber(id string, value float64) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		r.SetMissing(id)
		return
	}
	f := float32(value)
	r.mu.Lock()
	e, err := r.lookupLocked(id, KindSensor)
	if err != nil {
		r.mu.Unlock()
		return
	}
	prev := r.values[id]
	if prev.Valid && prev.Number == f {
		r.mu.Unlock()
		return
	}
	r.values[id] = Value{Valid: true, Number: f}
	hook := r.onUpdate
	_ = e
	r.mu.Unlock()
	if hook != nil {
		hook()
	}
}

// SetBool updates a binary sensor.
func (r *Registry) SetBool(id string, value bool) {
	r.mu.Lock()
	if _, err := r.lookupLocked(id, KindBinarySensor); err != nil {
		r.mu.Unlock()
		return
	}
	prev := r.values[id]
	if prev.Valid && prev.Bool == value {
		r.mu.Unlock()
		return
	}
	r.values[id] = Value{Valid: true, Bool: value}
	hook := r.onUpdate
	r.mu.Unlock()
	if hook != nil {
		hook()
	}
}

// SetText updates a text sensor.
func (r *Registry) SetText(id string, value string) {
	r.mu.Lock()
	if _, err := r.lookupLocked(id, KindTextSensor); err != nil {
		r.mu.Unlock()
		return
	}
	prev := r.values[id]
	if prev.Valid && prev.Text == value {
		r.mu.Unlock()
		return
	}
	r.values[id] = Value{Valid: true, Text: value}
	hook := r.onUpdate
	r.mu.Unlock()
	if hook != nil {
		hook()
	}
}

// SetMissing clears an entity's valid state (HA shows unknown/unavailable).
func (r *Registry) SetMissing(id string) {
	r.mu.Lock()
	if _, ok := r.byID[id]; !ok {
		r.mu.Unlock()
		return
	}
	prev := r.values[id]
	if !prev.Valid {
		r.mu.Unlock()
		return
	}
	r.values[id] = Value{}
	hook := r.onUpdate
	r.mu.Unlock()
	if hook != nil {
		hook()
	}
}
