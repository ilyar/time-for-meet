import os, json, time, urllib.request, sys
T = os.environ["EVER_UNIVER_AGENT_TELEGRAPH_API_KEY"]
CHAT = -1006009485604
def call(m, **p):
    req = urllib.request.Request(f"https://api.telegram.org/bot{T}/{m}", json.dumps(p).encode(), {"Content-Type": "application/json"})
    try:
        return json.load(urllib.request.urlopen(req, timeout=40))
    except urllib.error.HTTPError as e:
        return json.load(e)
def kb(n, marks=None):
    marks = marks or {}
    rows, row = [], []
    for i in range(n):
        row.append({"text": marks.get(i, "✕") + str(i), "callback_data": f"p1|t|{i}"})
        if len(row) == 4: rows.append(row); row = []
    if row: rows.append(row)
    return {"inline_keyboard": rows}
log = open("/tmp/spk/log.txt", "a")
def out(*a):
    s = " ".join(str(x) for x in a); print(s); log.write(s + "\n"); log.flush()
r = call("sendMessage", chat_id=CHAT, text="Спайк: нажмите кнопку, бот пришлёт эфемерное сообщение только вам", reply_markup={"inline_keyboard": [[{"text": "Выбрать время", "callback_data": "go"}]]})
out("card", r.get("ok"), r.get("description"))
off = None; t0 = time.time(); cq = None
while time.time() - t0 < 900 and not cq:
    u = call("getUpdates", offset=off, timeout=20, allowed_updates=["callback_query"])
    for x in u.get("result", []):
        off = x["update_id"] + 1
        if "callback_query" in x: cq = x["callback_query"]
if not cq: out("no tap"); sys.exit()
uid = cq["from"]["id"]; out("tap from", uid, "msg", cq.get("message", {}).get("message_id"))
for n in (40, 100):
    r = call("sendMessage", chat_id=CHAT, text=f"Эфемерный тест, кнопок: {n}", reply_markup=kb(n), ephemeral_message_parameters={"receiver_user_id": uid, "callback_query_id": cq["id"]})
    out("send", n, r.get("ok"), r.get("description"), json.dumps(r.get("result"), ensure_ascii=False)[:300])
    if r.get("ok") or n == 100: break
call("answerCallbackQuery", callback_query_id=cq["id"])
res = r.get("result") or {}
mid = res.get("message_id") or res.get("ephemeral_message_id")
out("ephemeral id", mid)
if r.get("ok"):
    lat = []
    for i in range(25):
        t = time.time()
        e = call("editEphemeralMessageReplyMarkup", chat_id=CHAT, receiver_user_id=uid, ephemeral_message_id=mid, reply_markup=kb(n, {i % n: "✅"}))
        lat.append(round(time.time() - t, 2))
        if not e.get("ok"): out("edit", i, "FAIL", e.get("description"), e.get("parameters"))
    out("edits done", len(lat), "latency", lat)
    open("/tmp/spk/state.json", "w").write(json.dumps({"uid": uid, "mid": mid, "n": n, "t": time.time()}))
