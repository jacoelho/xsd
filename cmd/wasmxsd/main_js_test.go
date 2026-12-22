//go:build js && wasm

package main

import (
	"encoding/json"
	"strings"
	"syscall/js"
	"testing"
)

func TestJSStringArgumentAcceptsPrimitiveString(t *testing.T) {
	value, err := jsStringArgument(js.ValueOf("root"), "XML", 4)
	if err != nil || value != "root" {
		t.Fatalf("jsStringArgument() = %q, %v; want root, no error", value, err)
	}
}

func TestJSStringArgumentAllowsBoundedUTF8ExpansionForExactAPIByteCheck(t *testing.T) {
	value, err := jsStringArgument(js.ValueOf("€"), "XML", 3)
	if err != nil || value != "€" {
		t.Fatalf("jsStringArgument() = %q, %v; want euro sign, no error", value, err)
	}
}

func TestJSStringArgumentRejectsOversizePrimitiveBeforeConversion(t *testing.T) {
	value, err := jsStringArgument(js.ValueOf("root"), "XML", 3)
	if value != "" || err == nil || err.Error() != "XML exceeds 3 bytes limit" {
		t.Fatalf("jsStringArgument() = %q, %v; want empty value and byte-limit error", value, err)
	}
}

func TestJSStringArgumentRejectsNonStringBeforeBoxing(t *testing.T) {
	value, err := jsStringArgument(js.ValueOf(42), "XML", 3)
	if value != "" || err == nil || err.Error() != "XML must be a string" {
		t.Fatalf("jsStringArgument() = %q, %v; want empty value and type error", value, err)
	}
}

func TestFormatXMLJSRejectsInvalidArguments(t *testing.T) {
	tests := []struct {
		name    string
		args    []js.Value
		wantErr string
	}{
		{name: "wrong arity", wantErr: "invalid number of arguments"},
		{name: "non-string XML", args: []js.Value{js.ValueOf(42)}, wantErr: "XML must be a string"},
		{
			name:    "oversize XML",
			args:    []js.Value{js.ValueOf(strings.Repeat("x", int(maxXMLBytes)+1))},
			wantErr: "XML exceeds " + byteLimit(maxXMLBytes) + " limit",
		},
		{
			name:    "XML over the byte limit in fewer UTF-16 units",
			args:    []js.Value{js.ValueOf(strings.Repeat("€", int(maxXMLBytes)/3+1))},
			wantErr: "XML exceeds " + byteLimit(maxXMLBytes) + " limit",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var response formatResponse
			decodeJSResponse(t, formatXMLJS(tt.args), &response)
			if response.Status != statusError || response.Error != tt.wantErr {
				t.Fatalf("formatXMLJS() error = %q, want %q", response.Error, tt.wantErr)
			}
		})
	}
}

func TestFormatXMLJSReturnsSerializedFormatResponse(t *testing.T) {
	var response formatResponse
	decodeJSResponse(t, formatXMLJS([]js.Value{js.ValueOf(`<root><child/></root>`)}), &response)
	if response.Status != statusOK || response.Error != "" || response.XML != "<root>\n  <child/>\n</root>" {
		t.Fatalf("formatXMLJS() = %+v, want formatted XML response", response)
	}
}

func TestValidateXMLJSRejectsInvalidArguments(t *testing.T) {
	tests := []struct {
		name    string
		args    []js.Value
		wantErr string
	}{
		{name: "wrong arity", wantErr: "invalid number of arguments"},
		{
			name:    "non-string XML",
			args:    []js.Value{js.ValueOf(42), js.ValueOf(testSchema)},
			wantErr: "XML must be a string",
		},
		{
			name:    "non-string XSD",
			args:    []js.Value{js.ValueOf(`<root/>`), js.ValueOf(42)},
			wantErr: "XSD must be a string",
		},
		{
			name:    "oversize XML",
			args:    []js.Value{js.ValueOf(strings.Repeat("x", int(maxXMLBytes)+1)), js.ValueOf(testSchema)},
			wantErr: "XML exceeds " + byteLimit(maxXMLBytes) + " limit",
		},
		{
			name:    "oversize XSD",
			args:    []js.Value{js.ValueOf(`<root/>`), js.ValueOf(strings.Repeat("x", int(maxXSDBytes)+1))},
			wantErr: "XSD exceeds " + byteLimit(maxXSDBytes) + " limit",
		},
		{
			name:    "XML over the byte limit in fewer UTF-16 units",
			args:    []js.Value{js.ValueOf(strings.Repeat("€", int(maxXMLBytes)/3+1)), js.ValueOf(testSchema)},
			wantErr: "XML exceeds " + byteLimit(maxXMLBytes) + " limit",
		},
		{
			name:    "XSD over the byte limit in fewer UTF-16 units",
			args:    []js.Value{js.ValueOf(`<root/>`), js.ValueOf(strings.Repeat("€", int(maxXSDBytes)/3+1))},
			wantErr: "XSD exceeds " + byteLimit(maxXSDBytes) + " limit",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var response validateResponse
			decodeJSResponse(t, (&validationAdapter{}).validateXMLJS(tt.args), &response)
			if response.Status != statusError || response.Error != tt.wantErr {
				t.Fatalf("(&validationAdapter{}).validateXMLJS() error = %q, want %q", response.Error, tt.wantErr)
			}
		})
	}
}

func TestValidateXMLJSReturnsSerializedValidationResponse(t *testing.T) {
	args := []js.Value{js.ValueOf(`<root><v>1</v></root>`), js.ValueOf(testSchema)}
	var response validateResponse
	decodeJSResponse(t, (&validationAdapter{}).validateXMLJS(args), &response)
	if response.Status != statusValid || response.Error != "" || len(response.Errors) != 0 {
		t.Fatalf("(&validationAdapter{}).validateXMLJS() = %+v, want valid response", response)
	}
}

func decodeJSResponse(t *testing.T, data string, response any) {
	t.Helper()
	if err := json.Unmarshal([]byte(data), response); err != nil {
		t.Fatalf("decode JS callback response %q: %v", data, err)
	}
}
