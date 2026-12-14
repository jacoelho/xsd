package tests_test

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

// Frozen generated input: a generator change must fail the run instead of
// silently changing the workload commits are compared on.
const (
	largePaymentsTransactions   = 13_000
	largePaymentsDocumentLen    = 11426960
	largePaymentsDocumentSHA256 = "f505b5671885f2670dcd7d99398e766669f24a48c249e2b6b9760ce66365defd"
	largePaymentsSchemaSHA256   = "64a6199f9941f11ce4f55e460a274040eeac0bc978dd4dd9581e09ef323092e9"
)

// BenchmarkLargePaymentsValidation validates a synthetic credit-transfer batch
// shaped like an ISO 20022 pacs.008 message, excluding generation and
// compilation: namespace-qualified elements nested up to nine deep with one
// attribute kind, optional elements and choices in every transaction, and leaf
// values restricted by digit, bound, pattern, length and enumeration facets.
func BenchmarkLargePaymentsValidation(b *testing.B) {
	data := largePaymentsDocument(largePaymentsTransactions)
	requireFrozenInput(b, "payments document", data, largePaymentsDocumentLen, largePaymentsDocumentSHA256)
	requireFrozenInput(b, "payments schema", []byte(largePaymentsSchema), len(largePaymentsSchema), largePaymentsSchemaSHA256)
	engine, err := xsd.Compile(xsd.Bytes("payments.xsd", []byte(largePaymentsSchema)))
	if err != nil {
		b.Fatal(err)
	}
	opts := xsd.ValidateOptions{MaxInstanceBytes: int64(len(data))}
	requirePaymentsValidationWork(b, engine, data)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		r := &benchmarkInputReader{r: bytes.NewReader(data)}
		if err := engine.ValidateWithOptions(r, opts); err != nil {
			b.Fatal(err)
		}
		if r.n != int64(len(data)) {
			b.Fatalf("validator read %d bytes, want %d", r.n, len(data))
		}
	}
}

var paymentsDefects = []documentDefect{
	{name: "amount below minInclusive", open: `<InstdAmt Ccy="EUR">`, close: `</InstdAmt>`, value: replaceWith("0.00"), code: xsderrors.CodeValidationFacet},
	{name: "amount beyond fractionDigits", open: `<InstdAmt Ccy="EUR">`, close: `</InstdAmt>`, value: replaceWith("10.505"), code: xsderrors.CodeValidationFacet},
	{name: "amount beyond totalDigits", open: `<InstdAmt Ccy="EUR">`, close: `</InstdAmt>`, value: replaceWith("123456789012345.67"), code: xsderrors.CodeValidationFacet},
	{name: "amount outside pattern", open: `<InstdAmt Ccy="EUR">`, close: `</InstdAmt>`, value: replaceWith("+10.50"), code: xsderrors.CodeValidationFacet},
	{name: "date outside pattern", open: `<IntrBkSttlmDt>`, close: `</IntrBkSttlmDt>`, value: replaceWith("2026-11-28Z"), code: xsderrors.CodeValidationFacet},
	{name: "date outside value space", open: `<IntrBkSttlmDt>`, close: `</IntrBkSttlmDt>`, value: replaceWith("2026-02-30"), code: xsderrors.CodeValidationFacet},
	{name: "identifier outside pattern", open: `<IBAN>`, close: `</IBAN>`, value: replaceWith("de00"), code: xsderrors.CodeValidationFacet},
	{name: "enumeration", open: `<ChrgBr>`, close: `</ChrgBr>`, value: replaceWith("NONE"), code: xsderrors.CodeValidationFacet},
	{name: "text beyond maxLength", open: `<TxId>`, close: `</TxId>`, value: replaceWith(strings.Repeat("T", 36)), code: xsderrors.CodeValidationFacet},
	{name: "both choice branches", open: `</IBAN>`, close: `</Id>`, value: replaceWith(`<Othr><Id>X1</Id></Othr>`), message: "Othr", code: xsderrors.CodeValidationElement},
	{name: "required element missing after an optional one", open: `<Ref>`, close: `</Ref>`, message: "Ref", code: xsderrors.CodeValidationContent},
}

// requirePaymentsValidationWork proves, before any timer, that validation
// checks every construct the transactions exercise: each defect is reported
// once, inside the transaction that carries it, and the engine then accepts
// the valid document again.
func requirePaymentsValidationWork(b *testing.B, engine *xsd.Engine, data []byte) {
	b.Helper()
	validate := func(doc []byte) error {
		return engine.ValidateWithOptions(bytes.NewReader(doc), xsd.ValidateOptions{MaxInstanceBytes: int64(len(doc))})
	}
	if err := validate(data); err != nil {
		b.Fatalf("valid payments document: %v", err)
	}
	for _, defect := range paymentsDefects {
		mutated, at, message := defect.inject(b, data)
		first := bytes.LastIndex(mutated[:at], []byte("<CdtTrfTxInf>"))
		last := at + bytes.Index(mutated[at:], []byte("</CdtTrfTxInf>")) + len("</CdtTrfTxInf>")
		xerr := requireSingleDiagnostic(b, defect.name, validate(mutated), defect.code, message)
		if xerr.Line() != 1 || xerr.Column() <= int64(first) || xerr.Column() > int64(last) {
			b.Fatalf("%s: diagnostic at %d:%d, want line 1 in the transaction at columns (%d, %d]", defect.name, xerr.Line(), xerr.Column(), first, last)
		}
	}
	if err := validate(data); err != nil {
		b.Fatalf("valid payments document after defects: %v", err)
	}
}

type paymentsWriter struct{ buf []byte }

func (w *paymentsWriter) open(name string) {
	w.buf = append(append(append(w.buf, '<'), name...), '>')
}

func (w *paymentsWriter) close(name string) {
	w.buf = append(append(append(w.buf, '<', '/'), name...), '>')
}

func (w *paymentsWriter) leaf(name, value string) {
	w.buf = fmt.Appendf(w.buf, "<%s>%s</%s>", name, value, name)
}

func (w *paymentsWriter) leaff(name, format string, args ...any) {
	w.leaf(name, fmt.Sprintf(format, args...))
}

func (w *paymentsWriter) amount(name, value string) {
	w.buf = fmt.Appendf(w.buf, `<%s Ccy="EUR">%s</%s>`, name, value, name)
}

func (w *paymentsWriter) code(name, code string) {
	w.open(name)
	w.leaf("Cd", code)
	w.close(name)
}

func largePaymentsDocument(transactions int) []byte {
	w := &paymentsWriter{}
	w.buf = append(w.buf, `<?xml version="1.0" encoding="UTF-8"?><Document xmlns="urn:xsd-benchmark:payments">`...)
	w.open("FIToFICstmrCdtTrf")
	w.open("GrpHdr")
	w.leaf("MsgId", "MSG-20261128-0001")
	w.leaf("CreDtTm", "2026-11-28T09:30:00")
	w.leaf("NbOfTxs", strconv.Itoa(transactions))
	w.leaf("IntrBkSttlmDt", "2026-11-28")
	w.open("SttlmInf")
	w.leaf("SttlmMtd", "CLRG")
	w.close("SttlmInf")
	w.close("GrpHdr")
	for i := range transactions {
		writePayment(w, i)
	}
	w.close("FIToFICstmrCdtTrf")
	w.close("Document")
	return w.buf
}

func writePayment(w *paymentsWriter, i int) {
	amount := paymentAmount(i)
	w.open("CdtTrfTxInf")
	w.open("PmtId")
	if i%4 != 3 {
		w.leaff("InstrId", "INSTR-%09d", i)
	}
	w.leaff("EndToEndId", "E2E-%09d", i)
	w.leaff("TxId", "TX-%09d", i)
	if i%3 == 0 {
		w.leaff("UETR", "%08x-%04x-4%03x-8%03x-%012x", i, i%0xffff, i%0xfff, (i+7)%0xfff, i*31)
	}
	w.close("PmtId")
	if i%2 == 0 {
		w.open("PmtTpInf")
		w.code("SvcLvl", "SEPA")
		switch i % 6 {
		case 0:
			w.code("LclInstrm", "INST")
		case 2:
			w.open("LclInstrm")
			w.leaf("Prtry", "LOCAL-INSTRUMENT")
			w.close("LclInstrm")
		}
		if i%8 == 0 {
			w.code("CtgyPurp", "SALA")
		}
		w.close("PmtTpInf")
	}
	w.amount("IntrBkSttlmAmt", amount)
	w.leaff("IntrBkSttlmDt", "2026-11-%02d", 1+i%28)
	w.amount("InstdAmt", amount)
	w.leaf("ChrgBr", paymentChargeBearers[i%len(paymentChargeBearers)])
	writePaymentParty(w, "Dbtr", i)
	writePaymentAccount(w, "DbtrAcct", i)
	writePaymentAgent(w, "DbtrAgt", i)
	writePaymentAgent(w, "CdtrAgt", i+3)
	writePaymentParty(w, "Cdtr", i+1)
	writePaymentAccount(w, "CdtrAcct", i+5)
	if i%7 == 0 {
		w.code("Purp", "GDDS")
	}
	switch i % 4 {
	case 0:
		w.open("RmtInf")
		w.open("Strd")
		w.open("CdtrRefInf")
		w.code("Tp", "SCOR")
		w.leaff("Ref", "RF%02d%012d", 10+i%89, i)
		w.close("CdtrRefInf")
		w.close("Strd")
		w.close("RmtInf")
	case 1, 2:
		w.open("RmtInf")
		w.leaff("Ustrd", "Invoice %d for order %d", 100000+i, 7*i+11)
		w.close("RmtInf")
	}
	w.close("CdtTrfTxInf")
}

var (
	paymentChargeBearers = []string{"SLEV", "SLEV", "SLEV", "SHAR", "DEBT"}
	paymentCountries     = []string{"DE", "FR", "NL", "ES", "IT", "BE"}
	paymentInstitutions  = []string{"BANKDEFFXXX", "BENCFRPP", "TESTNL2A", "SYNTESMMXXX", "MOCKITRR", "FAKEBEBB", "DEMODEMM", "SAMPFRPPXXX"}
	paymentPartyNames    = []string{"Northwind Trading", "Blue Harbour Logistics", "Alder and Finch", "Quiet River Foods", "Lantern Works"}
)

// paymentAmount returns an amount in currency units: one in sixteen has no
// fraction part, the rest have two fraction digits.
func paymentAmount(i int) string {
	cents := 1 + i*7919%99_999_999
	if i%16 == 5 {
		return strconv.Itoa(1 + cents/100)
	}
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}

func writePaymentParty(w *paymentsWriter, name string, i int) {
	w.open(name)
	w.leaff("Nm", "%s %d", paymentPartyNames[i%len(paymentPartyNames)], i)
	if i%3 == 0 {
		w.open("PstlAdr")
		w.leaf("Ctry", paymentCountries[i%len(paymentCountries)])
		w.leaff("AdrLine", "%d Example Street", 1+i%200)
		if i%6 == 0 {
			w.leaff("AdrLine", "%05d Example Town", 10000+i%80000)
		}
		w.close("PstlAdr")
	}
	switch i % 10 {
	case 0:
		w.open("Id")
		w.open("OrgId")
		w.leaf("AnyBIC", paymentInstitutions[i%len(paymentInstitutions)])
		w.close("OrgId")
		w.close("Id")
	case 5:
		w.open("Id")
		w.open("OrgId")
		w.open("Othr")
		w.leaff("Id", "ORG-%08d", i)
		w.code("SchmeNm", "TXID")
		w.close("Othr")
		w.close("OrgId")
		w.close("Id")
	case 7:
		w.open("Id")
		w.open("PrvtId")
		w.open("DtAndPlcOfBirth")
		w.leaff("BirthDt", "19%02d-%02d-%02d", 50+i%50, 1+i%12, 1+i%28)
		w.leaf("CityOfBirth", "Example Town")
		w.leaf("CtryOfBirth", paymentCountries[i%len(paymentCountries)])
		w.close("DtAndPlcOfBirth")
		w.close("PrvtId")
		w.close("Id")
	}
	w.close(name)
}

func writePaymentAccount(w *paymentsWriter, name string, i int) {
	w.open(name)
	w.open("Id")
	if i%10 == 9 {
		w.open("Othr")
		w.leaff("Id", "ACCT-%010d", i)
		w.close("Othr")
	} else {
		w.leaff("IBAN", "%s%02d%018d", paymentCountries[i%len(paymentCountries)], 10+i%89, 1000+7*i)
	}
	w.close("Id")
	w.close(name)
}

func writePaymentAgent(w *paymentsWriter, name string, i int) {
	w.open(name)
	w.open("FinInstnId")
	w.leaf("BICFI", paymentInstitutions[i%len(paymentInstitutions)])
	w.close("FinInstnId")
	w.close(name)
}

const largePaymentsSchema = `<?xml version="1.0" encoding="UTF-8"?>
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns="urn:xsd-benchmark:payments" targetNamespace="urn:xsd-benchmark:payments" elementFormDefault="qualified">
  <xs:element name="Document" type="Document"/>
  <xs:complexType name="Document">
    <xs:sequence>
      <xs:element name="FIToFICstmrCdtTrf" type="CreditTransferBatch"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="CreditTransferBatch">
    <xs:sequence>
      <xs:element name="GrpHdr" type="GroupHeader"/>
      <xs:element name="CdtTrfTxInf" type="CreditTransfer" maxOccurs="unbounded"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="GroupHeader">
    <xs:sequence>
      <xs:element name="MsgId" type="Max35Text"/>
      <xs:element name="CreDtTm" type="xs:dateTime"/>
      <xs:element name="NbOfTxs" type="NumericText"/>
      <xs:element name="IntrBkSttlmDt" type="Date" minOccurs="0"/>
      <xs:element name="SttlmInf" type="SettlementInformation"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="SettlementInformation">
    <xs:sequence>
      <xs:element name="SttlmMtd" type="SettlementMethod"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="CreditTransfer">
    <xs:sequence>
      <xs:element name="PmtId" type="PaymentIdentification"/>
      <xs:element name="PmtTpInf" type="PaymentTypeInformation" minOccurs="0"/>
      <xs:element name="IntrBkSttlmAmt" type="CurrencyAmount"/>
      <xs:element name="IntrBkSttlmDt" type="Date" minOccurs="0"/>
      <xs:element name="InstdAmt" type="CurrencyAmount" minOccurs="0"/>
      <xs:element name="ChrgBr" type="ChargeBearer"/>
      <xs:element name="Dbtr" type="Party"/>
      <xs:element name="DbtrAcct" type="Account" minOccurs="0"/>
      <xs:element name="DbtrAgt" type="Agent"/>
      <xs:element name="CdtrAgt" type="Agent"/>
      <xs:element name="Cdtr" type="Party"/>
      <xs:element name="CdtrAcct" type="Account" minOccurs="0"/>
      <xs:element name="Purp" type="CodeOrProprietary" minOccurs="0"/>
      <xs:element name="RmtInf" type="RemittanceInformation" minOccurs="0"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="PaymentIdentification">
    <xs:sequence>
      <xs:element name="InstrId" type="Max35Text" minOccurs="0"/>
      <xs:element name="EndToEndId" type="Max35Text"/>
      <xs:element name="TxId" type="Max35Text"/>
      <xs:element name="UETR" type="UUID" minOccurs="0"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="PaymentTypeInformation">
    <xs:sequence>
      <xs:element name="SvcLvl" type="CodeOrProprietary" minOccurs="0"/>
      <xs:element name="LclInstrm" type="CodeOrProprietary" minOccurs="0"/>
      <xs:element name="CtgyPurp" type="CodeOrProprietary" minOccurs="0"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="CodeOrProprietary">
    <xs:choice>
      <xs:element name="Cd" type="Code"/>
      <xs:element name="Prtry" type="Max35Text"/>
    </xs:choice>
  </xs:complexType>
  <xs:complexType name="Party">
    <xs:sequence>
      <xs:element name="Nm" type="Max140Text" minOccurs="0"/>
      <xs:element name="PstlAdr" type="PostalAddress" minOccurs="0"/>
      <xs:element name="Id" type="PartyIdentification" minOccurs="0"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="PostalAddress">
    <xs:sequence>
      <xs:element name="Ctry" type="CountryCode" minOccurs="0"/>
      <xs:element name="AdrLine" type="Max70Text" minOccurs="0" maxOccurs="2"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="PartyIdentification">
    <xs:choice>
      <xs:element name="OrgId" type="OrganisationIdentification"/>
      <xs:element name="PrvtId" type="PersonIdentification"/>
    </xs:choice>
  </xs:complexType>
  <xs:complexType name="OrganisationIdentification">
    <xs:sequence>
      <xs:element name="AnyBIC" type="InstitutionCode" minOccurs="0"/>
      <xs:element name="Othr" type="GenericIdentification" minOccurs="0" maxOccurs="unbounded"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="PersonIdentification">
    <xs:sequence>
      <xs:element name="DtAndPlcOfBirth" type="BirthDetails" minOccurs="0"/>
      <xs:element name="Othr" type="GenericIdentification" minOccurs="0" maxOccurs="unbounded"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="BirthDetails">
    <xs:sequence>
      <xs:element name="BirthDt" type="xs:date"/>
      <xs:element name="CityOfBirth" type="Max35Text"/>
      <xs:element name="CtryOfBirth" type="CountryCode"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="GenericIdentification">
    <xs:sequence>
      <xs:element name="Id" type="Max35Text"/>
      <xs:element name="SchmeNm" type="CodeOrProprietary" minOccurs="0"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="Account">
    <xs:sequence>
      <xs:element name="Id" type="AccountIdentification"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="AccountIdentification">
    <xs:choice>
      <xs:element name="IBAN" type="AccountNumber"/>
      <xs:element name="Othr" type="GenericIdentification"/>
    </xs:choice>
  </xs:complexType>
  <xs:complexType name="Agent">
    <xs:sequence>
      <xs:element name="FinInstnId" type="FinancialInstitution"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="FinancialInstitution">
    <xs:sequence>
      <xs:element name="BICFI" type="InstitutionCode" minOccurs="0"/>
      <xs:element name="Nm" type="Max140Text" minOccurs="0"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="RemittanceInformation">
    <xs:choice>
      <xs:element name="Ustrd" type="Max140Text"/>
      <xs:element name="Strd" type="StructuredRemittance"/>
    </xs:choice>
  </xs:complexType>
  <xs:complexType name="StructuredRemittance">
    <xs:sequence>
      <xs:element name="CdtrRefInf" type="CreditorReference"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="CreditorReference">
    <xs:sequence>
      <xs:element name="Tp" type="CodeOrProprietary" minOccurs="0"/>
      <xs:element name="Ref" type="Max35Text"/>
    </xs:sequence>
  </xs:complexType>
  <xs:complexType name="CurrencyAmount">
    <xs:simpleContent>
      <xs:extension base="Amount">
        <xs:attribute name="Ccy" type="CurrencyCode" use="required"/>
      </xs:extension>
    </xs:simpleContent>
  </xs:complexType>
  <xs:simpleType name="Amount">
    <xs:restriction base="xs:decimal">
      <xs:minInclusive value="0.01"/>
      <xs:fractionDigits value="2"/>
      <xs:totalDigits value="16"/>
      <xs:pattern value="[0-9]{1,15}(\.[0-9]{1,5})?"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="Date">
    <xs:restriction base="xs:date">
      <xs:pattern value="[0-9]{4}-[0-9]{2}-[0-9]{2}"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="CurrencyCode">
    <xs:restriction base="xs:string">
      <xs:pattern value="[A-Z]{3}"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="CountryCode">
    <xs:restriction base="xs:string">
      <xs:pattern value="[A-Z]{2}"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="InstitutionCode">
    <xs:restriction base="xs:string">
      <xs:pattern value="[A-Z0-9]{4}[A-Z]{2}[A-Z0-9]{2}([A-Z0-9]{3})?"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="AccountNumber">
    <xs:restriction base="xs:string">
      <xs:pattern value="[A-Z]{2}[0-9]{2}[a-zA-Z0-9]{1,30}"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="UUID">
    <xs:restriction base="xs:string">
      <xs:pattern value="[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="NumericText">
    <xs:restriction base="xs:string">
      <xs:pattern value="[0-9]{1,15}"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="Code">
    <xs:restriction base="xs:string">
      <xs:minLength value="1"/>
      <xs:maxLength value="4"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="Max35Text">
    <xs:restriction base="xs:string">
      <xs:minLength value="1"/>
      <xs:maxLength value="35"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="Max70Text">
    <xs:restriction base="xs:string">
      <xs:minLength value="1"/>
      <xs:maxLength value="70"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="Max140Text">
    <xs:restriction base="xs:string">
      <xs:minLength value="1"/>
      <xs:maxLength value="140"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="ChargeBearer">
    <xs:restriction base="xs:string">
      <xs:enumeration value="DEBT"/>
      <xs:enumeration value="CRED"/>
      <xs:enumeration value="SHAR"/>
      <xs:enumeration value="SLEV"/>
    </xs:restriction>
  </xs:simpleType>
  <xs:simpleType name="SettlementMethod">
    <xs:restriction base="xs:string">
      <xs:enumeration value="INDA"/>
      <xs:enumeration value="INGA"/>
      <xs:enumeration value="COVE"/>
      <xs:enumeration value="CLRG"/>
    </xs:restriction>
  </xs:simpleType>
</xs:schema>
`
