"""Single-way USDⓈ-M OHLC bar-replay matching engine."""

from __future__ import annotations

from typing import Any

FEE = {"maker": 0.0002, "taker": 0.0005}
MMR = 0.005


def _sign(side: str) -> int:
    return 1 if side in ("long", "buy") else -1


def create_account(*, wallet: float = 10000.0, leverage: float = 20.0, mode: str = "isolated") -> dict[str, Any]:
    return {"wallet": float(wallet), "leverage": float(leverage), "mode": mode, "pos": None, "orders": [], "fills": []}


def liq_price(acct: dict[str, Any]) -> float | None:
    p = acct.get("pos")
    if not p:
        return None
    margin = p["margin"] if acct["mode"] == "isolated" else acct["wallet"]
    if p["side"] == "long":
        px = (p["qty"] * p["entry"] - margin) / (p["qty"] * (1.0 - MMR))
    else:
        px = (p["qty"] * p["entry"] + margin) / (p["qty"] * (1.0 + MMR))
    return px if px > 0 else None


def fill(acct: dict[str, Any], *, side: str, qty: float, price: float, liquidity: str = "taker") -> None:
    fee = qty * price * FEE[liquidity]
    acct["wallet"] -= fee
    left = float(qty)
    p = acct.get("pos")
    if p and _sign(side) != _sign(p["side"]):
        closing = min(left, p["qty"])
        acct["wallet"] += _sign(p["side"]) * (price - p["entry"]) * closing
        if acct["mode"] == "isolated":
            p["margin"] -= (p["margin"] * closing) / p["qty"]
        p["qty"] -= closing
        left -= closing
        if p["qty"] < 1e-12:
            acct["pos"] = None
    if left > 1e-12:
        if acct.get("pos") is None:
            acct["pos"] = {
                "side": "long" if _sign(side) > 0 else "short",
                "qty": 0.0,
                "entry": float(price),
                "margin": 0.0,
                "tp": None,
                "sl": None,
            }
        q = acct["pos"]
        q["entry"] = (q["entry"] * q["qty"] + price * left) / (q["qty"] + left)
        q["qty"] += left
        if acct["mode"] == "isolated":
            q["margin"] += (left * price) / acct["leverage"]
    acct["fills"].append({"side": side, "qty": qty, "price": price, "fee": fee})


def _triggers(acct: dict[str, Any]) -> list[dict[str, Any]]:
    out: list[dict[str, Any]] = []
    for o in acct["orders"]:
        if o["type"] == "limit":
            out.append({"level": o["price"], "dir": -1 if o["side"] == "buy" else 1, "kind": "limit", "order": o})
        else:
            out.append({"level": o["trigger"], "dir": 1 if o["side"] == "buy" else -1, "kind": "stop", "order": o})
    p = acct.get("pos")
    if p:
        is_long = p["side"] == "long"
        if p.get("sl") is not None:
            out.append({"level": p["sl"], "dir": -1 if is_long else 1, "kind": "sl"})
        lp = liq_price(acct)
        if lp is not None:
            out.append({"level": lp, "dir": -1 if is_long else 1, "kind": "liq"})
        if p.get("tp") is not None:
            out.append({"level": p["tp"], "dir": 1 if is_long else -1, "kind": "tp"})
    return out


def _execute(acct: dict[str, Any], hit: dict[str, Any], price: float) -> None:
    if hit["kind"] == "liq":
        p = acct["pos"]
        if acct["mode"] == "isolated":
            acct["wallet"] -= p["margin"]
        else:
            acct["wallet"] = max(
                0.0,
                acct["wallet"] + _sign(p["side"]) * (hit["level"] - p["entry"]) * p["qty"] - p["qty"] * hit["level"] * MMR,
            )
        acct["fills"].append(
            {"side": "sell" if p["side"] == "long" else "buy", "qty": p["qty"], "price": hit["level"], "fee": 0.0, "kind": "liquidation"}
        )
        acct["pos"] = None
        acct["orders"] = []
        return
    if hit["kind"] in ("tp", "sl"):
        p = acct["pos"]
        fill(acct, side="sell" if p["side"] == "long" else "buy", qty=p["qty"], price=price, liquidity="taker")
        return
    acct["orders"] = [o for o in acct["orders"] if o is not hit["order"]]
    fill(acct, side=hit["order"]["side"], qty=hit["order"]["qty"], price=price, liquidity="maker" if hit["kind"] == "limit" else "taker")


def process_bar(acct: dict[str, Any], bar: dict[str, float], prev_close: float | None = None) -> None:
    o, h, l, c = float(bar["o"]), float(bar["h"]), float(bar["l"]), float(bar["c"])
    pc = o if prev_close is None else float(prev_close)
    path = [o, l, h, c] if c >= o else [o, h, l, c]
    segments = [(pc, o, True)] + [(path[i], path[i + 1], False) for i in range(3)]
    for start, end, is_gap in segments:
        if start == end:
            continue
        d = 1 if end > start else -1
        at = start
        for _ in range(100):
            hits = [
                t
                for t in _triggers(acct)
                if t["dir"] == d and ((at <= t["level"] <= end) if d > 0 else (end <= t["level"] <= at))
            ]
            if not hits:
                break
            hits.sort(key=lambda t: d * t["level"])
            _execute(acct, hits[0], end if is_gap else hits[0]["level"])
            if not is_gap:
                at = hits[0]["level"]


__all__ = ["FEE", "MMR", "create_account", "fill", "liq_price", "process_bar"]
