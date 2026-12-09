//nolint:musttag
package dotnet

import (
	_ "embed"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/log"
)

//go:embed data/ReturnMessage.xml
var returnMessageSnippet string

// Serialization formatter names accepted by the Create* gadget functions.
const (
	BinaryFormatter             = "BinaryFormatter"
	LOSFormatter                = "LOSFormatter"
	SOAPFormatter               = "SOAPFormatter"
	SOAPFormatterWithExceptions = "SOAPFormatterWithExceptions"
	JSONFormatter               = "JSONFormatter"
)

// Backwards-compatible aliases for the upstream go-exploit naming.
const (
	FormatterBinaryFormatter             = BinaryFormatter
	FormatterLOSFormatter                = LOSFormatter
	FormatterSOAPFormatter               = SOAPFormatter
	FormatterSOAPFormatterWithExceptions = SOAPFormatterWithExceptions
	FormatterJSONFormatter               = JSONFormatter
)

func FormatLOS(input string) string {
	marker := "\xff"
	version := "\x01"
	token := string(byte(50))

	return marker + version + token + lengthPrefixedString(input)
}

// SOAP Formatter types and funcs.

type SOAPEnvelope struct {
	XMLName xml.Name `xml:"SOAP-ENV:Envelope"` // Specify the XML name with namespace
	Body    Body     `xml:"SOAP-ENV:Body"`     // Nested struct for Body

	Xsi           string `xml:"xmlns:xsi,attr"`
	Xsd           string `xml:"xmlns:xsd,attr"`
	SoapEnc       string `xml:"xmlns:SOAP-ENC,attr"`
	SoapEnv       string `xml:"xmlns:SOAP-ENV,attr"`
	Clr           string `xml:"xmlns:clr,attr"`
	EncodingStyle string `xml:"SOAP-ENV:encodingStyle,attr"`
}

type Body struct {
	Classes []any
}

type ClassDataNode struct { // dynamic element, needs everything defined manually
	XMLName     xml.Name
	ID          string     `xml:"id,attr"`
	Attrs       []xml.Attr `xml:",attr"`
	Content     string     `xml:",chardata"`
	MemberNodes []any
}

type MemberNode struct {
	XMLName xml.Name
	ID      string     `xml:"id,attr,omitempty"`
	HREF    string     `xml:"href,attr,omitempty"`
	XsiType string     `xml:"xsi:type,attr,omitempty"`
	XsiNull string     `xml:"xsi:null,attr,omitempty"`
	Content string     `xml:",innerxml"`
	Attrs   []xml.Attr `xml:",attr"`
}

func (memberNode *MemberNode) addAttribute(name string, value string) {
	memberNode.Attrs = append(memberNode.Attrs, xml.Attr{
		Name:  xml.Name{Local: name},
		Value: value,
	})
}

func (classData *ClassDataNode) addAttribute(name string, value string) {
	classData.Attrs = append(classData.Attrs, xml.Attr{
		Name:  xml.Name{Local: name},
		Value: value,
	})
}

func escapeTags(input string) string {
	// escaping only < and >, without this it encodes more than we'd like. this may cause issues but will address as needed
	escaped := strings.ReplaceAll(input, "<", "&lt;")

	return strings.ReplaceAll(escaped, ">", "&gt;")
}

func (body *Body) addClassWithMemberAndTypes(n int, record ClassWithMembersAndTypesRecord) error {
	baseClassName := record.ClassInfo.GetBaseClassName()

	classData := ClassDataNode{}
	ns := fmt.Sprintf("a%d", n)
	classData.XMLName.Local = fmt.Sprintf("%s:%s", ns, baseClassName)
	classData.ID = fmt.Sprintf("ref-%d", record.ClassInfo.ObjectID)                                                                               // id attr set
	libURL := fmt.Sprintf("http://schemas.microsoft.com/clr/nsassem/%s/%s", record.ClassInfo.GetLeadingClassName(), record.BinaryLibrary.Library) // xmlns:aN attr value
	classData.addAttribute("xmlns:"+ns, libURL)                                                                                                   //xmlns:aN attr set
	// add members to the classData, makes a new element for each member
	memberCount := record.ClassInfo.MemberCount
	if memberCount != len(record.ClassInfo.MemberNames) || memberCount != len(record.MemberTypeInfo.BinaryTypes) {
		return fmt.Errorf("dotnet: SOAP member count mismatch: memberNames %q, binaryTypes %q, memberCount %d", record.ClassInfo.MemberNames, record.MemberTypeInfo.BinaryTypes, memberCount)
	}

	for memberN := range memberCount {
		recordMember, ok := record.MemberValues[memberN].(Record)
		if ok {
			memberNode, err := recordMember.ToXML(record.ClassInfo, record.MemberTypeInfo, record.BinaryLibrary, memberN, ns)
			if err != nil {
				return fmt.Errorf("dotnet: failed to process record into XML: %w", err)
			}
			classData.MemberNodes = append(classData.MemberNodes, memberNode)

			continue
		}

		intValue, ok := record.MemberValues[memberN].(int)
		if ok {
			memberNode := MemberNode{}
			memberNode.XMLName.Local = record.ClassInfo.MemberNames[memberN]
			memberNode.Content = strconv.Itoa(intValue)

			classData.MemberNodes = append(classData.MemberNodes, memberNode)

			continue
		}

		boolValue, ok := record.MemberValues[memberN].(bool)
		if ok {
			memberNode := MemberNode{}
			memberNode.XMLName.Local = record.ClassInfo.MemberNames[memberN]
			memberNode.Content = strconv.FormatBool(boolValue)

			classData.MemberNodes = append(classData.MemberNodes, memberNode)

			continue
		}

		return fmt.Errorf("dotnet: invalid or unsupported SOAP member value for %q (index %d): %T", record.ClassInfo.MemberNames[memberN], memberN, record.MemberValues[memberN])
	}

	// wrapping it up
	body.Classes = append(body.Classes, classData)

	return nil
}

func FormatSOAP(records []Record) (string, SOAPEnvelope, error) {
	envelope := SOAPEnvelope{
		Xsi:           "http://www.w3.org/2001/XMLSchema-instance",
		Xsd:           "http://www.w3.org/2001/XMLSchema",
		SoapEnc:       "http://schemas.xmlsoap.org/soap/encoding/",
		SoapEnv:       "http://schemas.xmlsoap.org/soap/envelope/",
		Clr:           "http://schemas.microsoft.com/soap/encoding/clr/1.0",
		EncodingStyle: "http://schemas.xmlsoap.org/soap/encoding/",
	}

	body := Body{}

	for n, record := range records {
		arraySingleStringRecord, ok := record.(ArraySinglePrimitiveRecord)
		if ok {
			arrayClassDataNode, err := arraySingleStringRecord.ToXMLBespoke()
			if err != nil {
				return "", SOAPEnvelope{}, fmt.Errorf("dotnet: failed to convert primitive array to SOAP XML: %w", err)
			}
			body.Classes = append(body.Classes, arrayClassDataNode)
		}
		classWithMembersAndTypes, ok := record.(ClassWithMembersAndTypesRecord)
		if ok {
			if err := body.addClassWithMemberAndTypes(n+1, classWithMembersAndTypes); err != nil {
				return "", SOAPEnvelope{}, err
			}
		}
		systemClassWithMembersAndTypes, ok := record.(SystemClassWithMembersAndTypesRecord)
		if ok {
			mscorlib := mscorlibAssembly
			// convert it to the non-system  because it's basically the same thing but soap format needs a library
			binLib := BinaryLibraryRecord{Library: mscorlib} // hardcoded lib, don't need an ID because it won't get used
			tempClassRecord := ClassWithMembersAndTypesRecord{
				ClassInfo:      systemClassWithMembersAndTypes.ClassInfo,
				MemberTypeInfo: systemClassWithMembersAndTypes.MemberTypeInfo,
				MemberValues:   systemClassWithMembersAndTypes.MemberValues,
				BinaryLibrary:  binLib,
			}
			if err := body.addClassWithMemberAndTypes(n+1, tempClassRecord); err != nil {
				return "", SOAPEnvelope{}, err
			}
		}
	}

	envelope.Body = body

	xmlData, err := xml.Marshal(envelope)
	if err != nil {
		return "", SOAPEnvelope{}, fmt.Errorf("dotnet: failed to marshal SOAP envelope: %w", err)
	}

	log.Debugf("dotnet: generated via SOAPFormatter: %s", string(xmlData))

	return string(xmlData), envelope, nil
}

// used for rogue reporting server SOAP messages.
func FormatSOAPWithExceptions(records []Record) (string, error) {
	xmlData, _, err := FormatSOAP(records)
	if err != nil {
		return "", err
	}
	// quick and dirty replace but it's a static string, so should be fine. we're just adding them as a member of the body
	xmlData = strings.ReplaceAll(xmlData, "<SOAP-ENV:Body>", "<SOAP-ENV:Body>"+returnMessageSnippet)

	return xmlData, nil
}
