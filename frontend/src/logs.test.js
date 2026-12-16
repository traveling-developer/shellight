// Run by `npm test`; Node strips the types of logs.ts.
import assert from "node:assert/strict";
import test from "node:test";

import { append, filterLines, maxLines, plain, time, verdict } from "./logs.ts";

const line = (source, level, message, fields = []) => ({
  notice: false,
  time: "2026-12-16T15:29:36.412Z",
  source,
  level,
  message,
  fields,
});

const denied = "NET:OPEN [MED] DENIED /usr/bin/bash(61) -> example.com:80 [policy:- engine:opa]";
const lines = append([], [
  line("gateway", "INFO", "Sandbox phase changed"),
  line("sandbox", "OCSF", denied),
  line("sandbox", "OCSF", "SSH:OPEN [INFO] ALLOWED"),
  line("sandbox", "WARN", "Denied staged transparent connection", [{ key: "destination", value: "198.18.0.2:80" }]),
  { notice: true, time: "", source: "", level: "", message: "Some log lines may be missing here.", fields: null },
  line("sandbox", "INFO", "NET:OPEN [MED] DENIED only looks like OCSF"),
]);
const all = { source: "all", denials: false, search: "" };
const ids = (f) => filterLines(lines, { ...all, ...f }).map((l) => l.id);

test("filters, notices always show", () => {
  assert.deepEqual(ids({}), [1, 2, 3, 4, 5, 6]);
  assert.deepEqual(ids({ source: "gateway" }), [1, 5]);
  assert.deepEqual(ids({ source: "sandbox" }), [2, 3, 4, 5, 6]);
  assert.deepEqual(ids({ denials: true }), [2, 5]);
  assert.deepEqual(ids({ denials: true, source: "gateway" }), [5]);
});

test("search in message and fields, in any case", () => {
  assert.deepEqual(ids({ search: " EXAMPLE.com " }), [2, 5]);
  assert.deepEqual(ids({ search: "destination=198" }), [4, 5]);
  assert.deepEqual(ids({ search: "[policy:-" }), [2, 5]);
  assert.deepEqual(ids({ search: "nowhere" }), [5]);
});

test("verdict splits after the action of an OCSF line", () => {
  assert.deepEqual(verdict(lines[1]), {
    kind: "denied",
    head: "NET:OPEN [MED] DENIED",
    rest: " /usr/bin/bash(61) -> example.com:80 [policy:- engine:opa]",
  });
  assert.equal(verdict(lines[2]).kind, "allowed");
  for (const message of ["SSH:FAIL [LOW]", "EVENT [INFO] DENIEDX", "CONFIG:OBSERVATION [INFO] name DENIED"])
    assert.deepEqual(verdict(line("sandbox", "OCSF", message)), { kind: "", head: "", rest: message });
});

test("append numbers the lines and keeps the newest", () => {
  const many = Array.from({ length: maxLines }, (_, i) => line("gateway", "INFO", `m${i}`));
  const got = append(append([], many), [line("gateway", "INFO", "x"), line("gateway", "INFO", "y")]);
  assert.equal(got.length, maxLines);
  assert.deepEqual([got[0].id, got[0].message], [3, "m2"]);
  assert.deepEqual([got.at(-1).id, got.at(-1).message], [maxLines + 2, "y"]);
});

test("plain text", () => {
  assert.equal(
    plain(lines.slice(0, 5)),
    [
      "15:29:36 gateway INFO  Sandbox phase changed",
      `15:29:36 sandbox OCSF  ${denied}`,
      "15:29:36 sandbox OCSF  SSH:OPEN [INFO] ALLOWED",
      "15:29:36 sandbox WARN  Denied staged transparent connection destination=198.18.0.2:80",
      "--- Some log lines may be missing here.",
    ].join("\n"),
  );
  assert.equal(time(""), "--:--:--");
});
