// Run by `npm test`; Node strips the types of logs.ts.
import assert from "node:assert/strict";
import test from "node:test";

import { append, details, filterLines, maxLines, plain, preciseTime, time, verdict } from "./logs.ts";

const line = (source, level, message, fields = []) => ({
  notice: false,
  time: "2026-12-16T15:29:36.412Z",
  source,
  level,
  target: level === "OCSF" ? "ocsf" : "openshell_sandbox",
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

// Lines of the test gateway, and from the tests of OpenShell's shorthand.rs
// where it has none.
test("details of an OCSF line", () => {
  for (const [message, event, severity, rows] of [
    [
      "NET:OPEN [MED] DENIED /usr/bin/bash(67) -> example.org:80 [policy:- engine:opa] [reason:transparent_tcp_policy_denied]",
      "NET:OPEN · Denied",
      "Medium",
      { Destination: "example.org:80", Process: "/usr/bin/bash (pid 67)", Reason: "transparent_tcp_policy_denied" },
    ],
    [
      "NET:OPEN [INFO] ALLOWED /usr/bin/bash(60) -> example.com:80 [policy:allow_example_com_80 engine:opa]",
      "NET:OPEN · Allowed",
      "Informational",
      { Destination: "example.com:80", Process: "/usr/bin/bash (pid 60)", Policy: "allow_example_com_80" },
    ],
    [
      "NET:REFUSE [MED] DENIED example.org [reason:policy_dns_ineligible]",
      "NET:REFUSE · Denied",
      "Medium",
      { Destination: "example.org", Reason: "policy_dns_ineligible" },
    ],
    ["NET:LISTEN [INFO] 127.0.0.1:3128", "NET:LISTEN", "Informational", { Destination: "127.0.0.1:3128" }],
    ["NET:OPEN [INFO] [msg:relay open (channel_id=ch-42)]", "NET:OPEN", "Informational", { Message: "relay open (channel_id=ch-42)" }],
    [
      "NET:OPEN [HIGH] DENIED node(7) -> [::1]:443/tcp [policy:p engine:nftables] [reason:a [b] c]",
      "NET:OPEN · Denied",
      "High",
      { Destination: "[::1]:443/tcp", Process: "node (pid 7)", Policy: "p", Reason: "a [b] c" },
    ],
    [
      "HTTP:GET [INFO] ALLOWED curl(88) -> GET https://api.example.com/v1/item(1) [policy:default-egress engine:mechanistic]",
      "HTTP:GET · Allowed",
      "Informational",
      { Destination: "GET https://api.example.com/v1/item(1)", Process: "curl (pid 88)", Policy: "default-egress" },
    ],
    [
      "HTTP:POST [MED] DENIED POST http://httpbin.org:443/item(1) [policy:httpbin engine:l7] [attempt:2 cached:true reason:not in policy]",
      "HTTP:POST · Denied",
      "Medium",
      { Destination: "POST http://httpbin.org:443/item(1)", Policy: "httpbin", Reason: "not in policy", Message: "attempt:2 cached:true" },
    ],
    ["SSH:OPEN [INFO] ALLOWED", "SSH:OPEN · Allowed", "Informational", {}],
    ["SSH:FAIL [LOW]", "SSH:FAIL", "Low", {}],
    ["PROC:TERMINATE [INFO] /usr/bin/bash(65) [exit:0]", "PROC:TERMINATE", "Informational", { Message: "/usr/bin/bash(65) [exit:0]" }],
    ["CONFIG:LOADED [INFO] DENIED is free text [version:2]", "CONFIG:LOADED", "Informational", { Message: "DENIED is free text [version:2]" }],
    ["NET:OPEN [INFO] some new format", "NET:OPEN", "Informational", { Message: "some new format" }],
  ]) {
    const d = details(line("sandbox", "OCSF", message));
    assert.deepEqual([d.event, d.severity, Object.fromEntries(d.rows.map((r) => [r.label, r.value]))], [event, severity, rows], message);
  }
});

test("details of other lines and of OCSF lines that do not parse", () => {
  const rows = (l) => details(l).rows.map((r) => `${r.label}: ${r.value}`);
  assert.deepEqual(rows(lines[3]), [
    "Source: sandbox",
    "Level: WARN",
    "Target: openshell_sandbox",
    "Message: Denied staged transparent connection",
    "destination: 198.18.0.2:80",
  ]);
  for (const message of ["", "NET:OPEN", "NET:OPEN [NEW] DENIED x", "no shorthand at all"]) {
    const d = details(line("sandbox", "OCSF", message));
    assert.equal(d.event, "");
    assert.equal(d.rows.find((r) => r.label === "Message")?.value ?? "", message);
  }
});

test("time with milliseconds", () => {
  assert.equal(preciseTime("2026-12-16T15:29:36.412Z"), "15:29:36.412");
  assert.equal(preciseTime(""), "--:--:--");
});
