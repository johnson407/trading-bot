package runtime

import (
	"context"
	"errors"
	"time"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
)

// ErrTickNotFound is returned when a bot cannot be loaded for a tick.
var ErrTickNotFound = errors.New("bot not found")

// BotSettings is the decoded settings document stored on a bot.
type BotSettings = map[string]any

// Order is the runtime view of an exchange or paper order.
type Order = openOrder

// GridState is the runtime view of the active grid and its levels.
type GridState = gridState

// StrategyConfig is the persisted strategy document for a bot.
type StrategyConfig struct {
	Key           string
	Configuration []byte
	State         []byte
	StateVersion  int
}

// RiskLimits are the per-bot limits used by admission.
type RiskLimits struct {
	MaxOpenOrders       int
	MaxPositionNotional decimal.Decimal
	DailyLossLimit      decimal.Decimal
}

// AccountRisk is the account-wide daily-loss state for a user.
type AccountRisk struct {
	DailyLossLimit      decimal.Decimal
	DayStart            time.Time
	DayStartRealizedPnL decimal.Decimal
}

// TickSnapshot is everything a tick needs to make decisions.
type TickSnapshot struct {
	Bot            Bot
	Settings       BotSettings
	StrategyConfig StrategyConfig
	Grid           *GridState
	OpenOrders     []Order
	RiskLimits     RiskLimits
	AccountRisk    AccountRisk
}

// BotTimeChange carries the timestamps a tick wants to persist.
type BotTimeChange struct {
	LastTickAt       *time.Time
	LastSuccessfulAt *time.Time
	LastError        *string
}

// OrderChange carries an order status or fill update.
type OrderChange struct {
	ClientOrderID   string
	Status          string
	FilledQuantity  decimal.Decimal
	ExchangeOrderID *string
	ClosedAt        *time.Time
}

// GridLevelChange carries a level state transition.
type GridLevelChange struct {
	Sequence int
	State    LevelState
}

// GridChange carries grid creation, replacement, level, or stop changes.
type GridChange struct {
	Create      *GridState
	Replace     *GridState
	LevelStates []GridLevelChange
	Stop        bool
}

// RiskLimitChange carries a daily-loss baseline roll.
type RiskLimitChange struct {
	Scope               string
	DayStart            time.Time
	DayStartRealizedPnL decimal.Decimal
}

// RiskEvent is an auditable risk action.
type RiskEvent struct {
	Type      string
	Message   string
	Metadata  map[string]any
	CreatedAt time.Time
}

// ActivityEvent is an auditable bot action.
type ActivityEvent struct {
	Type      string
	Message   string
	Metadata  map[string]any
	CreatedAt time.Time
}

// TickChange is the single unit of write for a tick.
type TickChange struct {
	Fills         []execution.Fill
	Orders        []OrderChange
	Inventory     *InventoryChange
	Ledger        []LedgerEntry
	Grid          *GridChange
	StrategyState []byte
	BotTimes      BotTimeChange
	Settings      *[]byte
	RiskLimits    []RiskLimitChange
	RiskEvents    []RiskEvent
	Activity      []ActivityEvent
}

// InventoryChange replaces the bot's inventory balances after the tick's fills.
type InventoryChange struct {
	Base         decimal.Decimal
	Quote        decimal.Decimal
	AverageEntry decimal.Decimal
	RealizedPnL  decimal.Decimal
	Fees         decimal.Decimal
}

// LedgerEntry records one inventory movement caused by a fill.
type LedgerEntry struct {
	FillClientOrderID string
	Side              string
	Quantity          decimal.Decimal
	Price             decimal.Decimal
	BaseDelta         decimal.Decimal
	QuoteDelta        decimal.Decimal
	BaseBalance       decimal.Decimal
	QuoteBalance      decimal.Decimal
	AverageEntry      decimal.Decimal
	RealizedPnL       decimal.Decimal
}

// TickStore loads and commits one bot tick atomically.
type TickStore interface {
	LoadTick(ctx context.Context, botID int64) (TickSnapshot, error)
	CommitTick(ctx context.Context, botID int64, change TickChange) error
}

// MemoryTickStore is the in-memory TickStore used by unit tests.
type MemoryTickStore struct {
	snapshots  map[int64]TickSnapshot
	commits    map[int64][]TickChange
	LoadErr    error
	CommitErr  error
	commitHook func(botID int64, change TickChange) error
}

// NewMemoryTickStore creates an empty in-memory store.
func NewMemoryTickStore() *MemoryTickStore {
	return &MemoryTickStore{
		snapshots: map[int64]TickSnapshot{},
		commits:   map[int64][]TickChange{},
	}
}

// Seed installs a snapshot for a bot.
func (s *MemoryTickStore) Seed(botID int64, snapshot TickSnapshot) {
	s.snapshots[botID] = snapshot
}

// LoadTick returns the seeded snapshot.
func (s *MemoryTickStore) LoadTick(_ context.Context, botID int64) (TickSnapshot, error) {
	if s.LoadErr != nil {
		return TickSnapshot{}, s.LoadErr
	}

	snapshot, ok := s.snapshots[botID]
	if !ok {
		return TickSnapshot{}, ErrTickNotFound
	}

	return snapshot, nil
}

// CommitTick records the change for assertions.
func (s *MemoryTickStore) CommitTick(_ context.Context, botID int64, change TickChange) error {
	if s.CommitErr != nil {
		return s.CommitErr
	}
	if s.commitHook != nil {
		if err := s.commitHook(botID, change); err != nil {
			return err
		}
	}

	s.commits[botID] = append(s.commits[botID], change)

	return nil
}

// Commits returns the changes recorded for a bot.
func (s *MemoryTickStore) Commits(botID int64) []TickChange {
	return s.commits[botID]
}
