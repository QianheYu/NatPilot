package proto

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// newFakeIGDListServer stands up a minimal IGD v2 device whose SOAP actions are
// answered by the caller-supplied handler.
func newFakeIGDListServer(t *testing.T, soap http.HandlerFunc) *IGDClient {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "rootDesc") {
			w.Header().Set("Content-Type", "text/xml")
			fmt.Fprintf(w, `<?xml version="1.0"?>
<root xmlns="urn:schemas-upnp-org:device-1-0">
  <specVersion><major>1</major><minor>0</minor></specVersion>
  <device>
    <deviceType>urn:schemas-upnp-org:device:InternetGatewayDevice:2</deviceType>
    <friendlyName>List Test Router</friendlyName>
    <UDN>uuid:list-test</UDN>
    <deviceList>
      <device>
        <deviceType>urn:schemas-upnp-org:device:WANDevice:2</deviceType>
        <serviceList>
          <service>
            <serviceType>urn:schemas-upnp-org:service:WANIPConnection:2</serviceType>
            <controlURL>http://%s/ctl/IPConn</controlURL>
          </service>
        </serviceList>
      </device>
    </deviceList>
  </device>
</root>`, strings.TrimPrefix(srv.URL, "http://"))
			return
		}
		soap(w, r)
	}))
	t.Cleanup(srv.Close)

	cfg, _, err := DescribeGateway(context.Background(), srv.URL+"/rootDesc.xml", 3*time.Second)
	if err != nil {
		t.Fatalf("DescribeGateway: %v", err)
	}
	client := NewIGDClient(*cfg)
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func soapFault(w http.ResponseWriter, code, desc string) {
	w.Header().Set("Content-Type", "text/xml")
	fmt.Fprintf(w, `<?xml version="1.0"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><detail><UPnPError><errorCode>%s</errorCode><errorDescription>%s</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`, code, desc)
}

// An empty mapping table is a normal answer: miniupnpd reports error 713
// already for index 0, which used to be misread as "cannot enumerate" and made
// the gateway-truth comparison (and the UI listing) impossible.
func TestListMappingsEmptyTableIsNotAnError(t *testing.T) {
	client := newFakeIGDListServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("SOAPAction"), "GetGenericPortMappingEntry") {
			soapFault(w, "713", "SpecifiedArrayIndexInvalid")
			return
		}
		soapFault(w, "401", "Invalid Action")
	})
	list, err := client.ListMappings(context.Background())
	if err != nil {
		t.Fatalf("ListMappings on an empty gateway returned %v, want empty list", err)
	}
	if len(list) != 0 {
		t.Errorf("ListMappings = %v, want empty", list)
	}
}

// A gateway that does not implement the enumeration action stays "unsupported"
// so callers can fall back instead of mistaking it for "no mappings".
func TestListMappingsUnsupportedAction(t *testing.T) {
	client := newFakeIGDListServer(t, func(w http.ResponseWriter, r *http.Request) {
		soapFault(w, "401", "Invalid Action")
	})
	if _, err := client.ListMappings(context.Background()); err != ErrNotSupported {
		t.Errorf("ListMappings error = %v, want ErrNotSupported", err)
	}
}

func TestListMappingsParsesEntriesUntilEndOfList(t *testing.T) {
	client := newFakeIGDListServer(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(r.Header.Get("SOAPAction"), "GetGenericPortMappingEntry") {
			soapFault(w, "401", "Invalid Action")
			return
		}
		if strings.Contains(string(body), "<NewPortMappingIndex>1</NewPortMappingIndex>") {
			soapFault(w, "713", "SpecifiedArrayIndexInvalid")
			return
		}
		w.Header().Set("Content-Type", "text/xml")
		fmt.Fprint(w, `<?xml version="1.0"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:GetGenericPortMappingEntryResponse xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:2">
<NewRemoteHost></NewRemoteHost><NewExternalPort>5001</NewExternalPort><NewProtocol>TCP</NewProtocol>
<NewInternalPort>5001</NewInternalPort><NewInternalClient>192.168.1.20</NewInternalClient>
<NewEnabled>1</NewEnabled><NewPortMappingDescription>nas</NewPortMappingDescription>
<NewLeaseDuration>86400</NewLeaseDuration>
</u:GetGenericPortMappingEntryResponse></s:Body></s:Envelope>`)
	})
	list, err := client.ListMappings(context.Background())
	if err != nil {
		t.Fatalf("ListMappings: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("ListMappings = %d entries, want 1", len(list))
	}
	m := list[0]
	if m.Protocol != "tcp" || m.ExternalPort != 5001 || m.InternalPort != 5001 ||
		m.InternalHost != "192.168.1.20" || m.LeaseSeconds != 86400 {
		t.Errorf("parsed mapping = %+v", m)
	}
}
