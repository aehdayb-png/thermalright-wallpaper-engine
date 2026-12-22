package rgb

import (
	"encoding/binary"
	"fmt"
	"net"
	"io"
	"testing"
)

func put16(b []byte,v uint16) []byte { var x [2]byte; binary.LittleEndian.PutUint16(x[:],v); return append(b,x[:]...) }
func put32(b []byte,v uint32) []byte { var x [4]byte; binary.LittleEndian.PutUint32(x[:],v); return append(b,x[:]...) }
func putString(b []byte,s string) []byte { b=put16(b,uint16(len(s)+1)); return append(append(b,[]byte(s)...),0) }

func TestParseDeviceProtocol1(t *testing.T) {
	var b []byte
	b=put32(b,0) // data_size placeholder
	b=put32(b,7) // type
	b=putString(b,"Gigabyte B850")
	b=putString(b,"Gigabyte")
	b=putString(b,"Motherboard controller")
	b=putString(b,"1.0")
	b=putString(b,"serial")
	b=putString(b,"I2C")
	b=put16(b,1) // modes
	b=put32(b,0) // active mode
	b=putString(b,"Static")
	for i:=0;i<9;i++ { b=put32(b,0) } // protocol v1 mode fields
	b=put16(b,0) // mode colors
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
	binary.LittleEndian.PutUint32(b[:4],uint32(len(b)))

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

func TestSetColorUsesOpenRGBByteOrderAndPacketLength(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()
	c := &Client{conn: clientConn, customMode: make(map[uint32]bool)}
	done := make(chan error, 1)
	go func(){ done <- c.SetColor(2,-1,1,0x11,0x22,0x33) }()
	readPacket := func() (uint32, []byte, error) {
		h:=make([]byte,16)
		if _,err:=io.ReadFull(serverConn,h);err!=nil{return 0,nil,err}
		n:=binary.LittleEndian.Uint32(h[12:16])
		b:=make([]byte,n)
		if n>0 { if _,err:=io.ReadFull(serverConn,b);err!=nil{return 0,nil,err} }
		return binary.LittleEndian.Uint32(h[8:12]),b,nil
	}
	kind,_,err:=readPacket()
	if err!=nil {t.Fatal(err)}
	if kind!=packetCustomMode {t.Fatalf("first packet kind=%d",kind)}
	kind,data,err:=readPacket()
	if err!=nil {t.Fatal(err)}
	if kind!=packetUpdateLEDs {t.Fatalf("update packet kind=%d",kind)}
	if got:=binary.LittleEndian.Uint32(data[:4]);got!=uint32(len(data)){t.Fatalf("packet length field=%d, actual=%d",got,len(data))}
	if got:=binary.LittleEndian.Uint32(data[6:10]);got!=0x00332211 {t.Fatalf("RGB packed value=%08x",got)}
	if err:=<-done;err!=nil {t.Fatal(err)}
}

func TestPingReadsOpenRGBDeviceCount(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()
	c := &Client{conn: clientConn}
	serverErr:=make(chan error,1)
	go func(){
		h:=make([]byte,16)
		if _,err:=io.ReadFull(serverConn,h);err!=nil{serverErr<-err;return}
		if binary.LittleEndian.Uint32(h[8:12])!=packetCount{serverErr<-fmt.Errorf("request kind=%d",binary.LittleEndian.Uint32(h[8:12]));return}
		reply:=make([]byte,16)
		copy(reply,"ORGB")
		binary.LittleEndian.PutUint32(reply[8:12],packetCount)
		binary.LittleEndian.PutUint32(reply[12:16],4)
		if err:=writeAll(serverConn,reply);err!=nil{serverErr<-err;return}
		if err:=writeAll(serverConn,[]byte{2,0,0,0});err!=nil{serverErr<-err;return}
		serverErr<-nil
	}()
	if err:=c.Ping();err!=nil{t.Fatal(err)}
	if err:=<-serverErr;err!=nil{t.Fatal(err)}
}
