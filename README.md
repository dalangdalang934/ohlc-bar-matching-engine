# ohlc-bar-matching-engine

Minimalist, zero-dependency **Python** & **JavaScript** intrabar matching engine (~100 LOC) for **historical OHLC candlestick replay** and paper-trading simulators: handles limit/stop orders, take-profit / stop-loss priority, opening price gaps (`prevClose → open`), and isolated/cross forced liquidation.

- **Play Live in Browser (English)**: [Historical Kline Candlesticks Trainer (`holdwins.com/en/kline/`)](https://holdwins.com/en/kline/)
- **在线盲盘实战训练（中文）**: [K 线盘感训练器 (`holdwins.com/kline/`)](https://holdwins.com/kline/)

---

## Python Installation & Quick Start

```bash
pip install ohlc-bar-matching-engine
```

```python
from ohlc_bar_matching_engine import create_account, fill, process_bar

acct = create_account(wallet=10000, leverage=10, mode="isolated")
fill(acct, side="buy", qty=0.1, price=100000)
acct["pos"]["tp"] = 105000
process_bar(acct, {"o": 100500, "l": 99800, "h": 105500, "c": 104000}, prev_close=100000)
```

---

## The Intrabar Ordering Problem

Historical candlestick APIs provide only `[open, high, low, close]` without tick timestamps. When a single candle spans both a long position's Take-Profit and Stop-Loss (or crosses multiple resting orders across an opening gap), a deterministic path and priority rule is required:

1. **Gap Segment (`prevClose → open`)**: Every resting trigger crossed between the prior close and the new open executes at `open` without advancing the cursor past subsequent resting orders in the same gap.
2. **Intrabar Path**:
   - Bullish bar (`close >= open`): `open → low → high → close`
   - Bearish bar (`close < open`): `open → high → low → close`
3. **Trigger Priority**: Distance-first along each segment; ties place Stop-Loss ahead of Liquidation so valid protective stops fire before forced liquidation.

## Quick Start

```js
import { createAccount, fill, processBar } from './src/engine.mjs';

const acct = createAccount({ wallet: 10000, leverage: 10, mode: 'isolated' });
fill(acct, { side: 'buy', qty: 0.1, price: 100000, liquidity: 'taker' });
acct.pos.tp = 103000;
acct.pos.sl = 96000;

processBar(acct, { o: 100000, h: 104200, l: 98500, c: 103500 }, 100000);
console.log(acct);
```

## Related Open Tools & Guides

- [Kline Candlesticks Trainer (EN)](https://holdwins.com/en/kline/) · [K 线盘感训练器（中文）](https://holdwins.com/kline/)
- [Crypto Volume Profile & Chip Distribution](https://holdwins.com/chip-distribution/)
- [Perpetual Futures Liquidation Calculator](https://holdwins.com/en/futures-calculator/) · [合约计算器](https://holdwins.com/futures-calculator/)
- [Stop-Loss & Take-Profit Guide](https://holdwins.com/en/guides/binance-stop-loss-take-profit/) · [止盈止损设置教程](https://holdwins.com/guides/binance-stop-loss-take-profit/)

## License

MIT © [HoldWins](https://holdwins.com)

---

## Go Module Installation (`pkg.go.dev`)

```bash
go get github.com/dalangdalang934/ohlc-bar-matching-engine@latest
```

```go
import "matching" // github.com/dalangdalang934/ohlc-bar-matching-engine

acct := matching.NewAccount(10000, 20, "isolated")
acct.ProcessBar(matching.Bar{O: 95000, H: 96200, L: 94500, C: 95800}, 95000)
```

- **Go Module (`pkg.go.dev`)**: [https://pkg.go.dev/github.com/dalangdalang934/ohlc-bar-matching-engine](https://pkg.go.dev/github.com/dalangdalang934/ohlc-bar-matching-engine)
- **Interactive Blind Historical Replay & Stress Scenarios**:
  - Randomized 30-market replay terminal: [HoldWins Kline Trainer (EN)](https://holdwins.com/en/kline/) · [K 线盘感盲测训练器 (ZH)](https://holdwins.com/kline/)
  - Reproducible 600-candle historical volatility benchmarks: [52.1% De-Leveraging Crash (1H)](https://holdwins.com/en/kline/#g=KjsvMSQtOl1ZB0IVBAYMFFg&c=2145) · [+162% Breakout Squeeze (4H)](https://holdwins.com/en/kline/#g=OyAgMSQtOl1cB0IXR10ZFFg&c=1860) · [103.1% Two-Sided Wick Regime (1H)](https://holdwins.com/en/kline/#g=LCArISI6KidGXgRKBARcGw9f&c=2480)
- **Liquidation & Margin Modes**: [Isolated vs Cross Margin Guide](https://holdwins.com/guides/isolated-vs-cross-margin/) · [What Is Liquidation?](https://holdwins.com/guides/what-is-liquidation/) · [Replay Benchmark Notes](https://crypto-quant-notes.pages.dev/historical-ohlc-blind-replay-benchmarks)
