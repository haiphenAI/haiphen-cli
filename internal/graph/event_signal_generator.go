package graph

import (
	"crypto/sha256"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// EventType classifies the corporate event detected.
type EventType string

const (
	EventAcquisition      EventType = "acquisition"
	EventMerger           EventType = "merger"
	EventRestructuring    EventType = "restructuring"
	EventExecutiveChange  EventType = "executive_change"
	EventDivestiture      EventType = "divestiture"
	EventBankruptcy       EventType = "bankruptcy"
	EventIPO              EventType = "ipo"
	EventLitigation       EventType = "litigation"
	EventRegulatory       EventType = "regulatory"
	EventCybersecurity    EventType = "cybersecurity"
	EventWorkforce        EventType = "workforce"
	EventPartnership      EventType = "partnership"
	EventShareBuyback     EventType = "share_buyback"
	EventStockSplit       EventType = "stock_split"
	EventNewRelationship  EventType = "new_relationship"
	EventOwnershipChange  EventType = "ownership_change"
)

// EventSignal represents a trading signal generated from a graph change.
type EventSignal struct {
	EventType        EventType          `json:"event_type"`
	PrimaryEntity    Node               `json:"primary_entity"`
	AffectedEntities []AffectedEntity   `json:"affected_entities"`
	SignalStrength   float64            `json:"signal_strength"`
	PropagationPath  []PropagationStep  `json:"propagation_path,omitempty"`
	Timestamp        time.Time          `json:"timestamp"`
	Fingerprint      string             `json:"fingerprint"`
	Evidence         string             `json:"evidence,omitempty"`
}

// AffectedEntity records an entity impacted by the event with distance-decayed strength.
type AffectedEntity struct {
	Entity   Node    `json:"entity"`
	Strength float64 `json:"strength"`
	Distance int     `json:"distance"`
}

// PropagationStep records how the signal traveled through the graph.
type PropagationStep struct {
	FromID   string   `json:"from_id"`
	ToID     string   `json:"to_id"`
	EdgeType EdgeType `json:"edge_type"`
	Hop      int      `json:"hop"`
}

// EventSignalGenerator creates signals from graph events.
type EventSignalGenerator struct {
	store          *GraphStore
	seenEvents     map[string]time.Time // fingerprint -> last seen time
	dedupeWindow   time.Duration
	maxPropDepth   int
	decayFactor    float64
}

// EventSignalConfig configures the signal generator.
type EventSignalConfig struct {
	DedupeWindow time.Duration
	MaxPropDepth int
	DecayFactor  float64
}

// DefaultEventSignalConfig returns sensible defaults.
func DefaultEventSignalConfig() EventSignalConfig {
	return EventSignalConfig{
		DedupeWindow: 24 * time.Hour,
		MaxPropDepth: 3,
		DecayFactor:  0.5,
	}
}

// NewEventSignalGenerator creates a generator backed by the given graph store.
func NewEventSignalGenerator(store *GraphStore, cfg EventSignalConfig) *EventSignalGenerator {
	if cfg.MaxPropDepth <= 0 {
		cfg.MaxPropDepth = 3
	}
	if cfg.DecayFactor <= 0 {
		cfg.DecayFactor = 0.5
	}
	if cfg.DedupeWindow <= 0 {
		cfg.DedupeWindow = 24 * time.Hour
	}
	return &EventSignalGenerator{
		store:        store,
		seenEvents:   make(map[string]time.Time),
		dedupeWindow: cfg.DedupeWindow,
		maxPropDepth: cfg.MaxPropDepth,
		decayFactor:  cfg.DecayFactor,
	}
}

// GenerateFromEntities detects new events from freshly extracted entities and
// generates signals propagated through the graph.
func (esg *EventSignalGenerator) GenerateFromEntities(entities *EntitySet) []EventSignal {
	if entities == nil || len(entities.Entities) == 0 {
		return nil
	}

	var signals []EventSignal

	// Detect events from entity extraction results.
	events := esg.detectEvents(entities)

	for i := range events {
		signal := esg.buildSignal(&events[i])
		if signal == nil {
			continue
		}

		// Deduplicate.
		if esg.isDuplicate(signal.Fingerprint) {
			continue
		}
		esg.markSeen(signal.Fingerprint)

		signals = append(signals, *signal)
	}

	// Sort by signal strength (strongest first).
	sort.Slice(signals, func(i, j int) bool {
		return signals[i].SignalStrength > signals[j].SignalStrength
	})

	return signals
}

// GenerateFromNewEdges generates signals when new relationships are added to the graph.
func (esg *EventSignalGenerator) GenerateFromNewEdges(edges []Edge) []EventSignal {
	var signals []EventSignal

	for _, edge := range edges {
		evt := esg.classifyEdgeEvent(edge)
		if evt == nil {
			continue
		}

		signal := esg.buildSignal(evt)
		if signal == nil {
			continue
		}

		if esg.isDuplicate(signal.Fingerprint) {
			continue
		}
		esg.markSeen(signal.Fingerprint)

		signals = append(signals, *signal)
	}

	sort.Slice(signals, func(i, j int) bool {
		return signals[i].SignalStrength > signals[j].SignalStrength
	})

	return signals
}

// PurgeExpired removes stale entries from the dedup cache.
func (esg *EventSignalGenerator) PurgeExpired() int {
	now := time.Now()
	removed := 0
	for fp, ts := range esg.seenEvents {
		if now.Sub(ts) > esg.dedupeWindow {
			delete(esg.seenEvents, fp)
			removed++
		}
	}
	return removed
}

// ---------- Internal event detection ----------

type rawEvent struct {
	eventType EventType
	entity    Entity
	evidence  string
	baseScore float64
}

func (esg *EventSignalGenerator) detectEvents(entities *EntitySet) []rawEvent {
	var events []rawEvent

	for _, e := range entities.Entities {
		if e.Type == EntityEvent {
			evt := classifyEntityEvent(e)
			if evt != nil {
				events = append(events, *evt)
			}
		}
	}

	return events
}

func classifyEntityEvent(e Entity) *rawEvent {
	lower := strings.ToLower(e.Name)

	var evtType EventType
	var baseScore float64

	switch {
	case lower == "acquisition":
		evtType = EventAcquisition
		baseScore = 0.90
	case lower == "merger":
		evtType = EventMerger
		baseScore = 0.90
	case lower == "restructuring":
		evtType = EventRestructuring
		baseScore = 0.75
	case lower == "appointment" || lower == "resignation":
		evtType = EventExecutiveChange
		baseScore = 0.70
	case lower == "divestiture":
		evtType = EventDivestiture
		baseScore = 0.80
	case lower == "bankruptcy":
		evtType = EventBankruptcy
		baseScore = 0.95
	case lower == "ipo":
		evtType = EventIPO
		baseScore = 0.85
	case lower == "litigation" || lower == "settlement":
		evtType = EventLitigation
		baseScore = 0.65
	case lower == "patent":
		evtType = EventLitigation
		baseScore = 0.50
	case lower == "regulatory action":
		evtType = EventRegulatory
		baseScore = 0.70
	case lower == "cybersecurity incident":
		evtType = EventCybersecurity
		baseScore = 0.80
	case lower == "workforce reduction":
		evtType = EventWorkforce
		baseScore = 0.70
	case lower == "strategic partnership" || lower == "joint venture":
		evtType = EventPartnership
		baseScore = 0.65
	case lower == "share buyback":
		evtType = EventShareBuyback
		baseScore = 0.60
	case lower == "stock split":
		evtType = EventStockSplit
		baseScore = 0.55
	default:
		return nil
	}

	evidence := ""
	if len(e.Mentions) > 0 {
		evidence = e.Mentions[0].Text
	}

	return &rawEvent{
		eventType: evtType,
		entity:    e,
		evidence:  evidence,
		baseScore: baseScore,
	}
}

func (esg *EventSignalGenerator) classifyEdgeEvent(edge Edge) *rawEvent {
	esg.store.mu.RLock()
	defer esg.store.mu.RUnlock()

	source := esg.store.nodes[edge.SourceID]
	if source == nil {
		return nil
	}

	var evtType EventType
	var baseScore float64

	switch edge.EdgeType {
	case EdgeAcquired, EdgeAcquiredBy:
		evtType = EventAcquisition
		baseScore = 0.90
	case EdgeMergedWith:
		evtType = EventMerger
		baseScore = 0.90
	case EdgeOwns, EdgeOwnedBy, EdgeSubsidiaryOf, EdgeParentOf:
		evtType = EventOwnershipChange
		baseScore = 0.75
	case EdgeDirects, EdgeDirectedBy, EdgeOfficerOf, EdgeHasOfficer:
		evtType = EventExecutiveChange
		baseScore = 0.65
	case EdgePartnerOf:
		evtType = EventPartnership
		baseScore = 0.60
	case EdgeSupplies, EdgeSuppliedBy, EdgeCustomerOf, EdgeHasCustomer:
		evtType = EventNewRelationship
		baseScore = 0.50
	default:
		return nil
	}

	return &rawEvent{
		eventType: evtType,
		entity: Entity{
			Name: source.Label,
			Type: EntityCompany,
		},
		evidence:  fmt.Sprintf("New %s edge: %s -> %s", edge.EdgeType, edge.SourceID, edge.TargetID),
		baseScore: baseScore,
	}
}

// ---------- Signal building with propagation ----------

func (esg *EventSignalGenerator) buildSignal(evt *rawEvent) *EventSignal {
	esg.store.mu.RLock()
	defer esg.store.mu.RUnlock()

	// Find the primary entity node in the graph.
	var primaryNode *Node
	key := strings.ToLower(strings.TrimSpace(evt.entity.Name))

	// Try label index.
	if ids, ok := esg.store.labelIdx[key]; ok && len(ids) > 0 {
		if n, ok := esg.store.nodes[ids[0]]; ok {
			primaryNode = n
		}
	}

	// Try sanitized ID.
	if primaryNode == nil {
		id := sanitizeID(evt.entity.Name)
		if n, ok := esg.store.nodes[id]; ok {
			primaryNode = n
		}
	}

	// If entity not in graph, create a placeholder signal without propagation.
	if primaryNode == nil {
		fp := eventFingerprint(evt.eventType, evt.entity.Name, "")
		return &EventSignal{
			EventType: evt.eventType,
			PrimaryEntity: Node{
				Label:    evt.entity.Name,
				NodeType: NodeCompany,
			},
			SignalStrength: evt.baseScore,
			Timestamp:     time.Now().UTC(),
			Fingerprint:   fp,
			Evidence:      evt.evidence,
		}
	}

	// Propagate through the graph using BFS.
	affected, path := esg.propagate(primaryNode.ID, evt.baseScore)

	fp := eventFingerprint(evt.eventType, primaryNode.ID, evt.evidence)

	return &EventSignal{
		EventType:        evt.eventType,
		PrimaryEntity:    *primaryNode,
		AffectedEntities: affected,
		SignalStrength:   evt.baseScore,
		PropagationPath:  path,
		Timestamp:        time.Now().UTC(),
		Fingerprint:      fp,
		Evidence:         evt.evidence,
	}
}

// propagate performs BFS from primaryID, decaying signal strength with distance.
func (esg *EventSignalGenerator) propagate(primaryID string, baseScore float64) ([]AffectedEntity, []PropagationStep) {
	var affected []AffectedEntity
	var path []PropagationStep

	visited := map[string]bool{primaryID: true}
	type qItem struct {
		nodeID   string
		distance int
		strength float64
	}
	queue := []qItem{{nodeID: primaryID, distance: 0, strength: baseScore}}

	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]

		if item.distance >= esg.maxPropDepth {
			continue
		}

		nextStrength := item.strength * esg.decayFactor

		// Skip if signal too weak.
		if nextStrength < 0.05 {
			continue
		}

		// Explore outgoing edges.
		for eid := range esg.store.out[item.nodeID] {
			e := esg.store.edges[eid]
			if e == nil {
				continue
			}
			if visited[e.TargetID] {
				continue
			}
			visited[e.TargetID] = true

			target := esg.store.nodes[e.TargetID]
			if target == nil {
				continue
			}

			// Weight the propagation by relationship type.
			weight := relationshipPropWeight(e.EdgeType)
			adjustedStrength := nextStrength * weight

			if adjustedStrength >= 0.05 {
				affected = append(affected, AffectedEntity{
					Entity:   *target,
					Strength: math.Round(adjustedStrength*100) / 100,
					Distance: item.distance + 1,
				})
				path = append(path, PropagationStep{
					FromID:   item.nodeID,
					ToID:     e.TargetID,
					EdgeType: e.EdgeType,
					Hop:      item.distance + 1,
				})
				queue = append(queue, qItem{
					nodeID:   e.TargetID,
					distance: item.distance + 1,
					strength: adjustedStrength,
				})
			}
		}

		// Explore incoming edges.
		for eid := range esg.store.in[item.nodeID] {
			e := esg.store.edges[eid]
			if e == nil {
				continue
			}
			if visited[e.SourceID] {
				continue
			}
			visited[e.SourceID] = true

			source := esg.store.nodes[e.SourceID]
			if source == nil {
				continue
			}

			weight := relationshipPropWeight(e.EdgeType)
			adjustedStrength := nextStrength * weight

			if adjustedStrength >= 0.05 {
				affected = append(affected, AffectedEntity{
					Entity:   *source,
					Strength: math.Round(adjustedStrength*100) / 100,
					Distance: item.distance + 1,
				})
				path = append(path, PropagationStep{
					FromID:   item.nodeID,
					ToID:     e.SourceID,
					EdgeType: e.EdgeType,
					Hop:      item.distance + 1,
				})
				queue = append(queue, qItem{
					nodeID:   e.SourceID,
					distance: item.distance + 1,
					strength: adjustedStrength,
				})
			}
		}
	}

	// Sort affected by strength (descending).
	sort.Slice(affected, func(i, j int) bool {
		return affected[i].Strength > affected[j].Strength
	})

	return affected, path
}

// relationshipPropWeight controls how much signal passes through each edge type.
// Ownership and subsidiary edges propagate more strongly than commercial ones.
func relationshipPropWeight(et EdgeType) float64 {
	switch et {
	case EdgeOwns, EdgeOwnedBy, EdgeSubsidiaryOf, EdgeParentOf:
		return 1.0
	case EdgeAcquired, EdgeAcquiredBy, EdgeMergedWith:
		return 0.95
	case EdgeDirects, EdgeDirectedBy, EdgeOfficerOf, EdgeHasOfficer:
		return 0.7
	case EdgeInvestsIn, EdgeInvestedBy:
		return 0.6
	case EdgeSupplies, EdgeSuppliedBy, EdgeCustomerOf, EdgeHasCustomer:
		return 0.5
	case EdgePartnerOf:
		return 0.5
	case EdgeCreditorOf, EdgeDebtorOf:
		return 0.4
	case EdgeAffiliatedTo:
		return 0.3
	default:
		return 0.3
	}
}

// ---------- Dedup helpers ----------

func (esg *EventSignalGenerator) isDuplicate(fingerprint string) bool {
	if ts, ok := esg.seenEvents[fingerprint]; ok {
		if time.Since(ts) < esg.dedupeWindow {
			return true
		}
	}
	return false
}

func (esg *EventSignalGenerator) markSeen(fingerprint string) {
	esg.seenEvents[fingerprint] = time.Now()
}

func eventFingerprint(evtType EventType, entityID, evidence string) string {
	data := fmt.Sprintf("%s:%s:%s", evtType, entityID, evidence)
	hash := sha256.Sum256([]byte(data))
	return fmt.Sprintf("%x", hash[:16])
}
