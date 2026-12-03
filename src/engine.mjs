/**
 * Single-way USDⓈ-M OHLC bar-replay matching engine:
 * market/limit/stop orders, take-profit/stop-loss, inter-bar gap execution,
 * and isolated/cross forced liquidation.
 *
 * Powers the Historical Kline Trainer: https://holdwins.com/en/kline/
 */

const FEE = { maker: 0.0002, taker: 0.0005 };
const MMR = 0.005;
const sign = (side) => (side === 'long' || side === 'buy' ? 1 : -1);

export function createAccount({ wallet = 10000, leverage = 20, mode = 'isolated' } = {}) {
  return { wallet, leverage, mode, pos: null, orders: [], fills: [] };
}

export function liqPrice(acct) {
  const p = acct.pos;
  if (!p) return null;
  const margin = acct.mode === 'isolated' ? p.margin : acct.wallet;
  const price = p.side === 'long'
    ? (p.qty * p.entry - margin) / (p.qty * (1 - MMR))
    : (p.qty * p.entry + margin) / (p.qty * (1 + MMR));
  return price > 0 ? price : null;
}

export function fill(acct, { side, qty, price, liquidity = 'taker' }) {
  const fee = qty * price * FEE[liquidity];
  acct.wallet -= fee;
  let left = qty;
  const p = acct.pos;
  if (p && sign(side) !== sign(p.side)) {
    const closing = Math.min(left, p.qty);
    acct.wallet += sign(p.side) * (price - p.entry) * closing;
    if (acct.mode === 'isolated') p.margin -= (p.margin * closing) / p.qty;
    p.qty -= closing;
    left -= closing;
    if (p.qty < 1e-12) acct.pos = null;
  }
  if (left > 1e-12) {
    const q = (acct.pos ??= {
      side: sign(side) > 0 ? 'long' : 'short',
      qty: 0,
      entry: price,
      margin: 0,
      tp: null,
      sl: null,
    });
    q.entry = (q.entry * q.qty + price * left) / (q.qty + left);
    q.qty += left;
    if (acct.mode === 'isolated') q.margin += (left * price) / acct.leverage;
  }
  acct.fills.push({ side, qty, price, fee });
}

function triggers(acct) {
  const list = [];
  for (const o of acct.orders) {
    if (o.type === 'limit') list.push({ level: o.price, dir: o.side === 'buy' ? -1 : 1, kind: 'limit', order: o });
    else list.push({ level: o.trigger, dir: o.side === 'buy' ? 1 : -1, kind: 'stop', order: o });
  }
  const p = acct.pos;
  if (p) {
    const long = p.side === 'long';
    if (p.sl !== null) list.push({ level: p.sl, dir: long ? -1 : 1, kind: 'sl' });
    const liq = liqPrice(acct);
    if (liq !== null) list.push({ level: liq, dir: long ? -1 : 1, kind: 'liq' });
    if (p.tp !== null) list.push({ level: p.tp, dir: long ? 1 : -1, kind: 'tp' });
  }
  return list;
}

function execute(acct, hit, price) {
  if (hit.kind === 'liq') {
    const p = acct.pos;
    if (acct.mode === 'isolated') acct.wallet -= p.margin;
    else acct.wallet = Math.max(0, acct.wallet + sign(p.side) * (hit.level - p.entry) * p.qty - p.qty * hit.level * MMR);
    acct.fills.push({ side: p.side === 'long' ? 'sell' : 'buy', qty: p.qty, price: hit.level, fee: 0, kind: 'liquidation' });
    acct.pos = null;
    acct.orders = [];
    return;
  }
  if (hit.kind === 'tp' || hit.kind === 'sl') {
    return fill(acct, { side: acct.pos.side === 'long' ? 'sell' : 'buy', qty: acct.pos.qty, price, liquidity: 'taker' });
  }
  acct.orders = acct.orders.filter((o) => o !== hit.order);
  fill(acct, { side: hit.order.side, qty: hit.order.qty, price, liquidity: hit.kind === 'limit' ? 'maker' : 'taker' });
}

/**
 * Process a single OHLC bar `{ o, h, l, c }` following deterministic intrabar path:
 * - Bullish (`c >= o`): prevClose -> o (gap) -> l -> h -> c
 * - Bearish (`c < o`):  prevClose -> o (gap) -> h -> l -> c
 */
export function processBar(acct, bar, prevClose = bar.o) {
  const path = bar.c >= bar.o ? [bar.o, bar.l, bar.h, bar.c] : [bar.o, bar.h, bar.l, bar.c];
  const segments = [{ from: prevClose, to: bar.o, gap: true }];
  for (let i = 0; i < 3; i++) segments.push({ from: path[i], to: path[i + 1], gap: false });
  for (const { from, to, gap } of segments) {
    if (from === to) continue;
    const d = to > from ? 1 : -1;
    let at = from;
    for (let guard = 0; guard < 100; guard++) {
      const hits = triggers(acct).filter((t) => t.dir === d && (d > 0 ? t.level >= at && t.level <= to : t.level <= at && t.level >= to));
      if (!hits.length) break;
      hits.sort((a, b) => d * (a.level - b.level));
      execute(acct, hits[0], gap ? to : hits[0].level);
      if (!gap) at = hits[0].level;
    }
  }
}
