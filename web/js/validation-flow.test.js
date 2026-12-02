import assert from "node:assert/strict";
import test from "node:test";

import { runValidationFlow } from "./validation-flow.js";

test("validates the exact raw XML once before formatting", () => {
  const calls = [];
  const xml = "<root><value> raw </value></root>";

  const flow = runValidationFlow(xml, "schema", {
    validateXML(input, xsd) {
      calls.push(["validate", input, xsd]);
      return JSON.stringify({ status: "valid" });
    },
    formatXML(input) {
      calls.push(["format", input]);
      return JSON.stringify({ status: "ok", xml: "<root>\n  <value> raw </value>\n</root>" });
    },
  });

  assert.deepEqual(calls, [
    ["validate", xml, "schema"],
    ["format", xml],
  ]);
  assert.equal(flow.xml, "<root>\n  <value> raw </value>\n</root>");
});

test("does not format invalid XML", () => {
  let formatCalls = 0;
  const flow = runValidationFlow("<root>", "schema", {
    validateXML: () => JSON.stringify({ status: "invalid", errors: [{ message: "unclosed element" }] }),
    formatXML() {
      formatCalls++;
      return JSON.stringify({ status: "ok", xml: "changed" });
    },
  });

  assert.equal(formatCalls, 0);
  assert.equal(flow.xml, "<root>");
  assert.equal(flow.result.status, "invalid");
});

test("reports an invalid validation response", () => {
  const flow = runValidationFlow("<root/>", "schema", {
    validateXML: () => "not JSON",
    formatXML: () => {
      throw new Error("must not format");
    },
  });

  assert.match(flow.result.error, /^Invalid WASM response:/);
  assert.equal(flow.xml, "<root/>");
});

test("rejects contradictory and malformed validation result states", () => {
  for (const response of [
    { status: "invalid", errors: {} },
    { status: "invalid", errors: [] },
    { status: "valid", errors: [{ message: "contradiction" }] },
    { status: "valid", error: "contradiction" },
    { status: "error", error: "contradiction", errors: [] },
    { valid: true },
    null,
  ]) {
    const flow = runValidationFlow("<root/>", "schema", {
      validateXML: () => JSON.stringify(response),
      formatXML: () => {
        throw new Error("must not format");
      },
    });
    assert.deepEqual(flow.result, {
      status: "error",
      error: "Invalid WASM validation response",
    });
  }
});

test("rejects an answer that is not a JSON string", () => {
  for (const answer of [{ status: "valid" }, null, undefined, 7, "", "{"]) {
    const flow = runValidationFlow("<root/>", "schema", {
      validateXML: () => answer,
      formatXML: () => {
        throw new Error("must not format");
      },
    });
    assert.equal(flow.result.status, "error");
    assert.match(flow.result.error, /^Invalid WASM response: /);
    assert.equal(flow.xml, "<root/>");
  }
});

test("accepts operational errors with structured diagnostics", () => {
  const diagnostics = [{ source: "xml", code: "validation.xml", message: "malformed XML" }];
  const flow = runValidationFlow("<root>", "schema", {
    validateXML: () => JSON.stringify({ status: "error", error: "validation.xml: malformed XML", errors: diagnostics }),
    formatXML: () => {
      throw new Error("must not format");
    },
  });

  assert.deepEqual(flow, {
    result: { status: "error", error: "validation.xml: malformed XML", errors: diagnostics },
    xml: "<root>",
  });
});

test("uses successful formatted output", () => {
  const flow = runValidationFlow("<root/>", "schema", {
    validateXML: () => JSON.stringify({ status: "valid" }),
    formatXML: () => JSON.stringify({ status: "ok", xml: "<root />" }),
  });

  assert.deepEqual(flow, { result: { status: "valid" }, xml: "<root />" });
});

test("reports why a valid document was not reformatted", () => {
  const xml = "<root/>";
  const flow = runValidationFlow(xml, "schema", {
    validateXML: () => JSON.stringify({ status: "valid" }),
    formatXML: () => JSON.stringify({ status: "error", error: "XML formatted output byte limit exceeded" }),
  });

  assert.deepEqual(flow, {
    result: { status: "valid" },
    xml,
    formatError: "XML formatted output byte limit exceeded",
  });
});

test("reports a format call that throws or answers outside the response contract", () => {
  const xml = "<root/>";
  for (const [formatXML, formatError] of [
    [() => {
      throw new Error("format failed");
    }, "Invalid WASM response: Error: format failed"],
    [() => ({ status: "ok", xml: "<root />" }), "Invalid WASM response: TypeError: response is not a string"],
    [() => JSON.stringify({ status: "ok" }), "Invalid WASM format response"],
    [() => JSON.stringify({ status: "ok", xml: "<root />", error: "contradiction" }), "Invalid WASM format response"],
    [() => JSON.stringify({ status: "error" }), "Invalid WASM format response"],
    [() => JSON.stringify({ status: "error", error: "" }), "Invalid WASM format response"],
    [() => JSON.stringify({ status: "error", error: "failed", xml: "<root />" }), "Invalid WASM format response"],
    [() => JSON.stringify({ status: "valid" }), "Invalid WASM format response"],
    [() => JSON.stringify(null), "Invalid WASM format response"],
  ]) {
    const flow = runValidationFlow(xml, "schema", {
      validateXML: () => JSON.stringify({ status: "valid" }),
      formatXML,
    });
    assert.deepEqual(flow, { result: { status: "valid" }, xml, formatError });
  }
});
