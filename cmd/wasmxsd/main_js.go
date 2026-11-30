//go:build js && wasm

package main

import (
	"encoding/json"
	"syscall/js"
)

type limitCatalog struct {
	MaxXMLBytes int64 `json:"maxXMLBytes"` //nolint:tagliatelle // Browser API uses conventional initialisms.
	MaxXSDBytes int64 `json:"maxXSDBytes"` //nolint:tagliatelle // Browser API uses conventional initialisms.
}

func main() {
	adapter := &validationAdapter{}
	js.Global().Set("formatXML", js.FuncOf(formatXMLJS))
	js.Global().Set("validateXML", js.FuncOf(adapter.validateXMLJS))
	limitsJSON, err := json.Marshal(limitCatalog{
		MaxXMLBytes: maxXMLBytes,
		MaxXSDBytes: maxXSDBytes,
	})
	if err != nil {
		panic("marshal browser limits: " + err.Error())
	}
	js.Global().Set("xsdLimits", string(limitsJSON))
	select {}
}

func formatXMLJS(this js.Value, args []js.Value) any {
	if len(args) != 1 {
		return marshalResponse(formatFailure("invalid number of arguments"))
	}
	input, inputErr := jsStringArgument(args[0], "XML", maxXMLBytes)
	if inputErr != "" {
		return marshalResponse(formatFailure(inputErr))
	}
	return marshalResponse(formatXMLData(input))
}

func (a *validationAdapter) validateXMLJS(this js.Value, args []js.Value) any {
	if len(args) != 2 {
		return marshalResponse(validationFailure("invalid number of arguments"))
	}
	xmlText, xmlErr := jsStringArgument(args[0], "XML", maxXMLBytes)
	if xmlErr != "" {
		return marshalResponse(validationFailure(xmlErr))
	}
	xsdText, xsdErr := jsStringArgument(args[1], "XSD", maxXSDBytes)
	if xsdErr != "" {
		return marshalResponse(validationFailure(xsdErr))
	}
	return marshalResponse(a.validateXMLData(xmlText, xsdText))
}

// jsStringArgument copies a JavaScript string into Go. A string of more than
// maxBytes UTF-16 code units has more UTF-8 bytes than that, so it is rejected
// before the copy; the exact byte limit is applied to the copy by
// formatXMLData and validateXMLData.
func jsStringArgument(value js.Value, label string, maxBytes int64) (string, string) {
	if value.Type() != js.TypeString {
		return "", label + " must be a string"
	}
	boxed := js.Global().Get("Object").Invoke(value)
	if int64(boxed.Get("length").Int()) > maxBytes {
		return "", label + " exceeds " + byteLimit(maxBytes) + " limit"
	}
	return value.String(), ""
}

func marshalResponse(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return `{"status":"error","error":"internal serialization error"}`
	}
	return string(data)
}
