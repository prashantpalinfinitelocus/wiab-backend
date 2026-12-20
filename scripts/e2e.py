#!/usr/bin/env python3
"""End-to-end check of the WIAB API: login, sign up, two real game runs, cheating attempts, wins and leaderboard.

Uses the QA bypass numbers (OTP 808080), so it sends no SMS. Standard library only.

    BASE_URL=http://localhost:8130 python3 scripts/e2e.py
"""
import json
import os
import random
import sys
import time
import urllib.error
import urllib.request

BASE = os.environ.get("BASE_URL", "http://localhost:8130").rstrip("/") + "/backend/api/v1"
USERS = [("9999222200", "Asha Verma", "face-3"), ("9999222201", "Kabir Singh", "face-7")]
BYPASS_OTP = "808080"
PLAY_SECONDS = float(os.environ.get("PLAY_SECONDS", "25"))

passed = failed = 0


def call(method, path, body=None, token=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    try:
        with urllib.request.urlopen(req, timeout=15) as r:  # nosemgrep: dynamic-urllib-use-detected (QA script, BASE is the local test API)
            return r.status, json.loads(r.read() or b"{}")
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read() or b"{}")


def check(name, cond, detail=""):
    global passed, failed
    if cond:
        passed += 1
        print(f"  PASS  {name}")
    else:
        failed += 1
        print(f"  FAIL  {name}  {detail}")


def err_code(body):
    return (body.get("error") or {}).get("code")


def login(mobile):
    s, b = call("POST", "/auth/otp/request", {"mobile": mobile})
    check(f"OTP request {mobile}", s == 200, b)
    s, b = call("POST", "/auth/otp/verify", {"mobile": mobile, "otp": BYPASS_OTP})
    check(f"OTP verify {mobile}", s == 200 and b["data"]["access_token"], b)
    return b["data"]


class Player:
    """Plays from what the server sends, like the web client: maps server time to local time, taps targets."""

    def __init__(self, token, game, reaction=(0.35, 0.7)):
        self.token, self.state, self.reaction = token, game, reaction
        self.seq, self.bubbles, self.tapped = game["seq"], {}, set()
        self.cards = game["cards"]
        self.events = []
        self._anchor(game)

    def _anchor(self, st):
        # During the start countdown the server clock sits at 0 and starts in starts_in_ms.
        self.t0 = time.monotonic() - (st["elapsed_ms"] - st.get("starts_in_ms", 0)) / 1000
        for bb in st["bubbles"]:
            self.bubbles[bb["id"]] = bb
        self.events += st.get("events") or []
        self.state = st

    def now_ms(self):
        return int((time.monotonic() - self.t0) * 1000)

    def sync(self, taps):
        self.seq += 1
        s, b = call("POST", f"/game/sessions/{self.state['id']}/sync", {"seq": self.seq, "taps": taps}, self.token)
        if s != 200:
            raise RuntimeError(f"sync failed {s} {b}")
        self._anchor(b["data"])
        return b["data"]

    def due_taps(self, want_target=True):
        """Plays sticker and lane cards (the named sticker, or anything in the named lanes); to lose, taps the rest."""
        now, taps = self.now_ms(), []
        for bid, bb in self.bubbles.items():
            card = self.cards[bb["card"]]
            if bid in self.tapped or card["kind"] not in ("sticker", "lane") or any(m["kind"] == "line" for m in card["mods"]):
                continue
            at = bb["spawn_ms"] + int(random.uniform(*self.reaction) * 1000)
            if at > now or at > bb["end_ms"] - 80 or at < card["play_ms"]:
                continue
            x = bb["x"] + bb["vx"] * (at - bb["spawn_ms"]) / 1000
            right = bb["sticker"] == card.get("sticker") if card["kind"] == "sticker" else min(max(int(x * 4), 0), 3) in card["lanes"]
            if right == want_target:
                self.tapped.add(bid)
                taps.append({"b": bid, "t": at})
        return taps[:8]


def main():
    print(f"E2E against {BASE}")
    s, b = call("GET", "/game/config")
    check("public game config", s == 200 and b["data"]["lives"] == 3 and b["data"]["duration_ms"] == 283500 and b["data"]["card_count"] == 17, b)

    s, b = call("POST", "/auth/otp/request", {"mobile": "12345"})
    check("invalid mobile rejected", s == 400 and err_code(b) == "INVALID_INPUT", b)
    s, b = call("POST", "/auth/otp/verify", {"mobile": USERS[0][0], "otp": "111111"})
    check("wrong OTP rejected", s == 400 and err_code(b) == "OTP_INVALID", b)

    sessions = []
    for mobile, name, avatar in USERS:
        sess = login(mobile)
        tok = sess["access_token"]
        s, b = call("POST", "/game/sessions", {}, tok)
        if sess["is_new_user"]:
            check("game locked until sign up", s == 403 and err_code(b) == "PROFILE_INCOMPLETE", b)
            s, b = call("POST", "/me/signup", {"name": name, "avatar": avatar, "accepted_terms": False}, tok)
            check("sign up needs terms", s == 400 and err_code(b) == "TERMS_REQUIRED", b)
            s, b = call("POST", "/me/signup", {"name": name, "email": "", "avatar": avatar, "accepted_terms": True}, tok)
            check("sign up", s == 200 and b["data"]["profile_completed"], b)
        sessions.append(sess)

    tok = sessions[0]["access_token"]
    s, b = call("GET", "/me", None, tok)
    check("me", s == 200 and b["data"]["name"] == USERS[0][1], b)
    s, b = call("GET", "/me", None, "not-a-token")
    check("bad token rejected", s == 401, b)
    s, b = call("PUT", "/me/preferences", {"answers": {"q1": "not-an-option"}}, tok)
    check("bad preference rejected", s == 400, b)

    s, b = call("GET", "/game/lobby", None, tok)
    check("lobby", s == 200 and "best_today" in b["data"], b)
    s, b = call("GET", "/me/wins", None, tok)
    points_before = b["data"]["points"]

    # Run 1: tap only wrong stickers -> three lives gone, no points.
    s, b = call("POST", "/game/sessions", {}, tok)
    check("start run 1", s == 200 and b["data"]["status"] == "active" and len(b["data"]["cards"]) == 17, b)
    p = Player(tok, b["data"], reaction=(0.3, 0.5))
    deadline = time.monotonic() + 20
    while p.state["status"] != "over" and time.monotonic() < deadline:
        p.sync(p.due_taps(want_target=False)[:2])
        time.sleep(0.3)
    check("wrong taps end the run", p.state["status"] == "over" and p.state["end_reason"] == "lives_out", p.state.get("end_reason"))
    check("no points for a lost run", (p.state.get("result") or {}).get("points_awarded") == 0, p.state.get("result"))

    # Run 2: play properly for PLAY_SECONDS at human speed, with cheating attempts on the way.
    s, b = call("POST", "/game/sessions", {}, tok)
    p = Player(tok, b["data"])
    gid = p.state["id"]
    forged = p.sync([{"b": "0" * 20, "t": max(0, p.now_ms())}])
    check("forged bubble id ignored", forged["rejected"] == 1 and forged["score"] == 0, forged)
    s, rb = call("POST", f"/game/sessions/{gid}/sync", {"seq": p.seq, "taps": []}, tok)
    check("replayed sync refused", s == 409 and err_code(rb) == "GAME_SYNC_OUT_OF_SEQUENCE", rb)
    while not p.bubbles:  # the board is frozen while the first card shows
        time.sleep(0.4)
        p.sync([])
    some = next(iter(p.bubbles.values()))
    fast = p.sync([{"b": some["id"], "t": some["spawn_ms"] + 5}])
    check("inhumanly fast tap ignored", fast["rejected"] == 1, fast)
    p.tapped.add(some["id"])
    s, gb = call("POST", f"/game/sessions/{gid}/sync", {"seq": p.seq + 1, "taps": []}, sessions[1]["access_token"])
    check("another user cannot touch the run", s == 404, gb)

    end = time.monotonic() + PLAY_SECONDS
    paused = False
    while p.state["status"] == "active" and time.monotonic() < end:
        if p.state["status"] == "over":
            break
        p.sync(p.due_taps())
        if not paused and time.monotonic() > end - PLAY_SECONDS / 2:
            s, pb = call("POST", f"/game/sessions/{gid}/pause", None, tok)
            check("pause", s == 200 and pb["data"]["status"] == "paused", pb)
            frozen = pb["data"]["elapsed_ms"]
            time.sleep(1.5)
            s, rb = call("POST", f"/game/sessions/{gid}/resume", None, tok)
            check("clock frozen while paused", s == 200 and rb["data"]["elapsed_ms"] - frozen < 300, (frozen, rb["data"]["elapsed_ms"]))
            p._anchor(rb["data"])
            paused = True
        time.sleep(0.25)
    time.sleep(1.6)  # let the last taps settle
    if p.state["status"] != "over":
        p.sync([])
    s, fb = call("POST", f"/game/sessions/{gid}/finish", None, tok)
    st = fb["data"]
    res = st.get("result") or {}
    hits = sum(1 for e in p.events if e["kind"] in ("hit", "bonus"))
    print(f"       run 2: score {st['score']}, hits {hits}, lives {st['lives']}, streak best {res.get('best_streak')}")
    check("finished run has a result", s == 200 and st["status"] == "over" and res, fb)
    check("score comes from settled hits", st["score"] > 0 and hits > 5, st["score"])
    earns = PLAY_SECONDS >= 60  # a run counts for points from 60 s (risks brief Q-5)
    check("run earns My wins points" if earns else "short run earns nothing",
          res.get("points_awarded") == (10 if earns else 0) and not res.get("under_review"), res)
    s, b = call("POST", f"/game/sessions/{gid}/sync", {"seq": p.seq + 1, "taps": []}, tok)
    check("no syncs after the end", s == 409 and err_code(b) == "GAME_OVER", b)

    s, b = call("GET", "/me/wins", None, tok)
    check("wins points added", b["data"]["points"] == points_before + (10 if earns else 0), b)

    s, b = call("GET", "/leaderboard?period=daily", None, sessions[1]["access_token"])
    names = [e["name"] for e in b["data"]["entries"]]
    check("leaderboard lists the run", s == 200 and "Asha V." in names, b)
    check("leaderboard hides mobiles", all("9999" not in json.dumps(e) for e in b["data"]["entries"]))
    s, b = call("GET", "/leaderboard?period=daily", None, tok)
    check("leaderboard shows you", b["data"].get("you") and b["data"]["you"]["is_you"], b["data"].get("you"))
    s, b = call("GET", "/leaderboard?period=weekly")
    check("bad period rejected", s == 400, b)

    s, b = call("POST", "/auth/refresh", {"refresh_token": sessions[0]["refresh_token"]})
    check("refresh rotates", s == 200 and b["data"]["refresh_token"] != sessions[0]["refresh_token"], b)
    s, b = call("POST", "/auth/refresh", {"refresh_token": sessions[0]["refresh_token"]})
    check("reused refresh token refused", s == 401, b)

    print(f"\n{passed} passed, {failed} failed")
    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
