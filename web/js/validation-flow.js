// A valid document that could not be reformatted keeps its text and carries
// the reason in formatError; no other flow has that field.
export function runValidationFlow(xml, xsd, { validateXML, formatXML }) {
  const result = checkedResponse(() => validateXML(xml, xsd), isValidationResponse, "validation");
  if (result.status !== "valid") {
    return { result, xml };
  }
  const formatted = checkedResponse(() => formatXML(xml), isFormatResponse, "format");
  if (formatted.status === "ok") {
    return { result, xml: formatted.xml };
  }
  return { result, xml, formatError: formatted.error };
}

export function isValidationFlow(flow) {
  return flow && typeof flow === "object" && !Array.isArray(flow) &&
    typeof flow.xml === "string" && isValidationResponse(flow.result) &&
    (!Object.hasOwn(flow, "formatError") ||
      flow.result.status === "valid" && typeof flow.formatError === "string" && flow.formatError !== "");
}

function checkedResponse(call, isResponse, kind) {
  let response;
  try {
    response = parseResponse(call());
  } catch (err) {
    return { status: "error", error: `Invalid WASM response: ${err}` };
  }
  if (isResponse(response)) {
    return response;
  }
  return { status: "error", error: `Invalid WASM ${kind} response` };
}

function isValidationResponse(result) {
  if (!result || typeof result !== "object" || Array.isArray(result)) {
    return false;
  }
  switch (result.status) {
    case "valid":
      return !Object.hasOwn(result, "error") && !Object.hasOwn(result, "errors");
    case "invalid":
      return !Object.hasOwn(result, "error") && Array.isArray(result.errors) &&
        result.errors.length > 0 && result.errors.every(isDiagnostic);
    case "error":
      return typeof result.error === "string" && result.error !== "" &&
        (!Object.hasOwn(result, "errors") ||
          Array.isArray(result.errors) && result.errors.length > 0 && result.errors.every(isDiagnostic));
    default:
      return false;
  }
}

function isDiagnostic(diagnostic) {
  return diagnostic && typeof diagnostic === "object" &&
    !Array.isArray(diagnostic) && typeof diagnostic.message === "string" &&
    diagnostic.message !== "";
}

function isFormatResponse(result) {
  if (!result || typeof result !== "object" || Array.isArray(result)) {
    return false;
  }
  if (result.status === "ok") {
    return typeof result.xml === "string" && !Object.hasOwn(result, "error");
  }
  return result.status === "error" && typeof result.error === "string" &&
    result.error !== "" && !Object.hasOwn(result, "xml");
}

function parseResponse(value) {
  if (typeof value !== "string") {
    return value && typeof value === "object" ? value : {};
  }
  return JSON.parse(value || "{}");
}
