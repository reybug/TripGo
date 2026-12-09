import argparse
import json
import urllib.error
import urllib.request
import uuid
from pathlib import Path

parser = argparse.ArgumentParser()
parser.add_argument("--url", required=True)
parser.add_argument("--count", type=int, default=200)
parser.add_argument("--finish", action="store_true")
args = parser.parse_args()
base = args.url.rstrip("/")
state = Path(".tripgo/load-positions.json")


def call(path, body=None):
    data = json.dumps(body).encode() if body is not None else None
    request = urllib.request.Request(base + path, data=data, method="POST", headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(request, timeout=15) as response:
            return response.status, json.load(response)
    except urllib.error.HTTPError as error:
        with error:
            return error.code, json.load(error)


if args.finish:
    ids = json.loads(state.read_text())
    for trip_id in ids:
        status, body = call("/api/v1/trips/" + trip_id + "/finish")
        if status not in (200, 409):
            raise SystemExit("Finish failed: " + str((status, body)))
    state.unlink()
    print("Load-test trips completed:", len(ids))
else:
    if state.exists():
        raise SystemExit("Previous load test exists; use --finish first")
    if args.count <= 0:
        raise SystemExit("--count must be positive")
    state.parent.mkdir(exist_ok=True)
    ids = []
    state.write_text(json.dumps(ids))
    for _ in range(args.count):
        status, body = call("/api/v1/trips", {"user_id": str(uuid.uuid4()), "driver_id": str(uuid.uuid4()), "start_point": {"latitude": 59.93, "longitude": 30.33}, "end_point": {"latitude": 59.94, "longitude": 30.34}, "price": 100})
        if status != 201:
            raise SystemExit("Create failed: " + str((status, body)))
        ids.append(body["id"])
        state.write_text(json.dumps(ids))
    print("Active trips created:", len(ids))
    print("No coordinates sent; wait for the scanner tick.")
