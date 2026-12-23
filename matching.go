// Package matching implements a minimalist deterministic intrabar OHLC matching engine
// for historical candlestick replay, limit/stop orders, inter-bar opening gaps,
// take-profit/stop-loss execution priority, equity-curve max drawdown, and
// isolated/cross forced liquidation.
//
// Live interactive blind historical candlestick replay & risk calculators:
//   - https://holdwins.com/kline/ (K 线盘感盲测训练器：战绩海报与同局 PK)
//   - https://holdwins.com/en/kline/ (English Blind Historical Kline Trainer)
//   - https://holdwins.com/forex-calculator/ (币安 24/7 外汇点值与 100 倍强平计算器)
//   - https://holdwins.com/zh-tw/forex-calculator/ (外匯點值與保證金強平計算機)
//   - https://holdwins.com/en/forex-calculator/ (24/7 Forex Pip & 100x Liquidation Calculator)
//   - https://holdwins.com/crypto-price/bnb/ (1 BNB 等于多少人民币换算器)
//   - https://holdwins.com/crypto-price/xrp/ (1 XRP 等于多少人民币换算器)
//   - https://holdwins.com/crypto-price/pepe/ (100 万 PEPE 等于多少人民币换算器)
//   - https://holdwins.com/zh-tw/crypto-price/eth/ (1 ETH 換多少台幣計算機)
//   - https://holdwins.com/zh-tw/crypto-price/sol/ (1 SOL 換多少台幣計算機)
//   - https://holdwins.com/zh-tw/crypto-price/bnb/ (1 BNB 換多少台幣計算機)
package matching

import (
	"math"
	"sort"
)

const (
	MakerFee = 0.0002
	TakerFee = 0.0005
	MMR      = 0.005
)

// Bar represents an OHLC candlestick.
type Bar struct {
	O, H, L, C float64
}

// Order represents a resting limit or stop order.
type Order struct {
	ID      int
	Type    string // "limit" or "stop"
	Side    string // "buy" or "sell"
	Qty     float64
	Price   float64
	Trigger float64
}

// Position represents an open single-way perpetual position.
type Position struct {
	Side   string // "long" or "short"
	Qty    float64
	Entry  float64
	Margin float64
	TP     *float64
	SL     *float64
}

// Fill records an executed trade or forced liquidation.
type Fill struct {
	Side  string
	Qty   float64
	Price float64
	Fee   float64
	Kind  string
}

// Account holds wallet balance, margin mode, open position, resting orders, and fill history.
type Account struct {
	Wallet   float64
	Leverage float64
	Mode     string // "isolated" or "cross"
	Pos      *Position
	Orders   []Order
	Fills    []Fill
}

func sideSign(s string) float64 {
	if s == "long" || s == "buy" {
		return 1
	}
	return -1
}

// NewAccount initializes a paper-trading perpetual account.
func NewAccount(wallet, leverage float64, mode string) *Account {
	if wallet <= 0 {
		wallet = 10000
	}
	if leverage < 1 {
		leverage = 20
	}
	if mode == "" {
		mode = "isolated"
	}
	return &Account{Wallet: wallet, Leverage: leverage, Mode: mode}
}

// LiqPrice computes the estimated forced-liquidation price of the active position, or 0 if none.
func (a *Account) LiqPrice() float64 {
	if a.Pos == nil || a.Pos.Qty <= 0 {
		return 0
	}
	margin := a.Wallet
	if a.Mode == "isolated" {
		margin = a.Pos.Margin
	}
	var px float64
	if a.Pos.Side == "long" {
		px = (a.Pos.Qty*a.Pos.Entry - margin) / (a.Pos.Qty * (1.0 - MMR))
	} else {
		px = (a.Pos.Qty*a.Pos.Entry + margin) / (a.Pos.Qty * (1.0 + MMR))
	}
	if px > 0 {
		return px
	}
	return 0
}

// ExecuteFill applies a maker or taker execution against the account's single-way position.
func (a *Account) ExecuteFill(side string, qty, price float64, maker bool) {
	rate := TakerFee
	if maker {
		rate = MakerFee
	}
	fee := qty * price * rate
	a.Wallet -= fee
	left := qty

	if a.Pos != nil && sideSign(side) != sideSign(a.Pos.Side) {
		closing := math.Min(left, a.Pos.Qty)
		a.Wallet += sideSign(a.Pos.Side) * (price - a.Pos.Entry) * closing
		if a.Mode == "isolated" {
			a.Pos.Margin -= (a.Pos.Margin * closing) / a.Pos.Qty
		}
		a.Pos.Qty -= closing
		left -= closing
		if a.Pos.Qty < 1e-12 {
			a.Pos = nil
		}
	}
	if left > 1e-12 {
		if a.Pos == nil {
			posSide := "short"
			if sideSign(side) > 0 {
				posSide = "long"
			}
			a.Pos = &Position{Side: posSide, Entry: price}
		}
		a.Pos.Entry = (a.Pos.Entry*a.Pos.Qty + price*left) / (a.Pos.Qty + left)
		a.Pos.Qty += left
		if a.Mode == "isolated" {
			a.Pos.Margin += (left * price) / a.Leverage
		}
	}
	a.Fills = append(a.Fills, Fill{Side: side, Qty: qty, Price: price, Fee: fee, Kind: "trade"})
}

type trigger struct {
	level   float64
	dir     float64
	kind    string
	orderID int
	order   Order
}

func (a *Account) activeTriggers() []trigger {
	out := make([]trigger, 0, len(a.Orders)+3)
	for _, o := range a.Orders {
		if o.Type == "limit" {
			d := 1.0
			if o.Side == "buy" {
				d = -1.0
			}
			out = append(out, trigger{level: o.Price, dir: d, kind: "limit", orderID: o.ID, order: o})
		} else {
			d := -1.0
			if o.Side == "buy" {
				d = 1.0
			}
			out = append(out, trigger{level: o.Trigger, dir: d, kind: "stop", orderID: o.ID, order: o})
		}
	}
	if a.Pos != nil {
		long := a.Pos.Side == "long"
		if a.Pos.SL != nil {
			d := 1.0
			if long {
				d = -1.0
			}
			out = append(out, trigger{level: *a.Pos.SL, dir: d, kind: "sl"})
		}
		if liq := a.LiqPrice(); liq > 0 {
			d := 1.0
			if long {
				d = -1.0
			}
			out = append(out, trigger{level: liq, dir: d, kind: "liq"})
		}
		if a.Pos.TP != nil {
			d := -1.0
			if long {
				d = 1.0
			}
			out = append(out, trigger{level: *a.Pos.TP, dir: d, kind: "tp"})
		}
	}
	return out
}

// ProcessBar advances the matching engine across one OHLC bar with deterministic intrabar pathing.
func (a *Account) ProcessBar(bar Bar, prevClose float64) {
	if prevClose <= 0 {
		prevClose = bar.O
	}
	var pts [4]float64
	if bar.C >= bar.O {
		pts = [4]float64{bar.O, bar.L, bar.H, bar.C}
	} else {
		pts = [4]float64{bar.O, bar.H, bar.L, bar.C}
	}
	type seg struct {
		from, to float64
		gap      bool
	}
	segs := []seg{
		{prevClose, bar.O, true},
		{pts[0], pts[1], false},
		{pts[1], pts[2], false},
		{pts[2], pts[3], false},
	}

	for _, s := range segs {
		if s.from == s.to {
			continue
		}
		d := -1.0
		if s.to > s.from {
			d = 1.0
		}
		at := s.from
		for guard := 0; guard < 100; guard++ {
			var hits []trigger
			for _, t := range a.activeTriggers() {
				if t.dir != d {
					continue
				}
				if (d > 0 && t.level >= at && t.level <= s.to) || (d < 0 && t.level <= at && t.level >= s.to) {
					hits = append(hits, t)
				}
			}
			if len(hits) == 0 {
				break
			}
			sort.Slice(hits, func(i, j int) bool { return d*(hits[i].level-hits[j].level) < 0 })
			h := hits[0]
			execPx := h.level
			if s.gap {
				execPx = s.to
			}
			if h.kind == "liq" && a.Pos != nil {
				p := a.Pos
				if a.Mode == "isolated" {
					a.Wallet -= p.Margin
				} else {
					a.Wallet = math.Max(0, a.Wallet+sideSign(p.Side)*(h.level-p.Entry)*p.Qty-p.Qty*h.level*MMR)
				}
				closeSide := "buy"
				if p.Side == "long" {
					closeSide = "sell"
				}
				a.Fills = append(a.Fills, Fill{Side: closeSide, Qty: p.Qty, Price: h.level, Fee: 0, Kind: "liquidation"})
				a.Pos = nil
				a.Orders = nil
			} else if (h.kind == "tp" || h.kind == "sl") && a.Pos != nil {
				closeSide := "buy"
				if a.Pos.Side == "long" {
					closeSide = "sell"
				}
				a.ExecuteFill(closeSide, a.Pos.Qty, execPx, false)
			} else {
				filtered := a.Orders[:0]
				for _, o := range a.Orders {
					if o.ID != h.orderID {
						filtered = append(filtered, o)
					}
				}
				a.Orders = filtered
				a.ExecuteFill(h.order.Side, h.order.Qty, execPx, h.kind == "limit")
			}
			if !s.gap {
				at = h.level
			}
		}
	}
}


// MaxDrawdownPct computes peak-to-trough percentage drawdown (0..100) across an equity curve.
func MaxDrawdownPct(curve []float64) float64 {
	if len(curve) < 2 {
		return 0
	}
	peak := curve[0]
	maxDD := 0.0
	for _, eq := range curve {
		if eq > peak {
			peak = eq
		}
		if peak > 0 {
			dd := ((peak - eq) / peak) * 100.0
			if dd > maxDD {
				maxDD = dd
			}
		}
	}
	return math.Min(100, math.Max(0, maxDD))
}
