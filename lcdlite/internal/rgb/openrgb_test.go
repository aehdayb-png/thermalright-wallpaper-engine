package rgb

import (
	"encoding/binary"
	"testing"
)

func put16(b []byte,v uint16) []byte { var x [2]byte; binary.LittleEndian.PutUint16(x[:],v); return append(b,x[:]...) }
func put32(b []byte,v uint32) []byte { var x [4]byte; binary.LittleEndian.PutUint32(x[:],v); return append(b,x[:]...) }
func putString(b []byte,s string) []byte { b=put16(b,uint16(len(s)+1)); return append(append(b,[]byte(s)...),0) }

func TestParseDeviceProtocol1(t *testing.T) {
	var b []byte
	b=put32(b,0) // data_size
	b=put32(b,7) // type
	b=putString(b,"Gigabyte B850")
	b=putString(b,"Gigabyte")
	b=putString(b,"Motherboard controller")
	b=putString(b,"1.0")
	b=putString(b,"serial")
	b=putString(b,"I2C")
	b=put16(b,0) // modes
	b=put32(b,0) // active mode
	b=put16(b,1) // zones
	b=putString(b,"ARGB Header 1")
	b=put32(b,1) // zone type
	b=put32(b,1) // min LEDs
	b=put32(b,120) // max LEDs
	b=put32(b,6) // current LEDs
	b=put16(b,0) // no matrix
	b=put16(b,1) // LEDs
	b=putString(b,"LED 1")
	b=put32(b,0)
	b=put16(b,1) // colors
	b=put32(b,0x00112233)

	got,err:=parseDevice(3,b,1)
	if err!=nil { t.Fatal(err) }
	if got.ID!=3 || got.Name!="Gigabyte B850" || got.Vendor!="Gigabyte" || got.LEDs!=1 {
		t.Fatalf("unexpected controller: %+v",got)
	}
	if len(got.Zones)!=1 || got.Zones[0].Name!="ARGB Header 1" || got.Zones[0].LEDs!=6 {
		t.Fatalf("unexpected zones: %+v",got.Zones)
	}
}

func TestParseDeviceRejectsTruncatedData(t *testing.T) {
	if _,err:=parseDevice(0,[]byte{1,2,3},1); err==nil {
		t.Fatal("expected truncated packet error")
	}
}
