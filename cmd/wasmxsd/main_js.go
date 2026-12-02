//go:build js && wasm

package main

import (
	"encoding/json"
	"fmt"
	"syscall/js"
)

type limitCatalog struct {
	MaxXMLBytes int64 `json:"maxXMLBytes"` //nolint:tagliatelle // Browser API uses conventional initialisms.
	MaxXSDBytes int64 `json:"maxXSDBytes"` //nolint:tagliatelle // Browser API uses conventional initialisms.
}

func main() {
	adapter := &validationAdapter{}
	js.Global().Set("formatXML", stringFunc(formatXMLJS))
	js.Global().Set("validateXML", stringFunc(adapter.validateXMLJS))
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

// stringFunc exposes respond to JavaScript as a function that answers a string.
func stringFunc(respond func(args []js.Value) string) js.Func {
	return js.FuncOf(func(_ js.Value, args []js.Value) any {
		return respond(args)
	})
}

func formatXMLJS(args []js.Value) string {
	if len(args) != 1 {
		return marshalResponse(formatFailure("invalid number of arguments"))
	}
	input, err := jsStringArgument(args[0], "XML", maxXMLBytes)
	if err != nil {
		return marshalResponse(formatFailure(err.Error()))
	}
	return marshalResponse(formatXMLData(input))
}

func (a *validationAdapter) validateXMLJS(args []js.Value) string {
	if len(args) != 2 {
		return marshalResponse(validationFailure("invalid number of arguments"))
	}
	xmlText, err := jsStringArgument(args[0], "XML", maxXMLBytes)
	if err != nil {
		return marshalResponse(validationFailure(err.Error()))
	}
	xsdText, err := jsStringArgument(args[1], "XSD", maxXSDBytes)
	if err != nil {
		return marshalResponse(validationFailure(err.Error()))
	}
	return marshalResponse(a.validateXMLData(xmlText, xsdText))
}

// jsStringArgument copies a JavaScript string into Go. A string of more than
// maxBytes UTF-16 code units has more UTF-8 bytes than that, so it is rejected
// before the copy; the exact byte limit is applied to the copy by
// formatXMLData and validateXMLData.
func jsStringArgument(value js.Value, label string, maxBytes int64) (string, error) {
	if value.Type() != js.TypeString {
		return "", fmt.Errorf("%s must be a string", label)
	}
	boxed := js.Global().Get("Object").Invoke(value)
	if int64(boxed.Get("length").Int()) > maxBytes {
		return "", fmt.Errorf("%s exceeds %s limit", label, byteLimit(maxBytes))
	}
	return value.String(), nil
}

func marshalResponse(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return `{"status":"error","error":"internal serialization error"}`
	}
	return string(data)
}
