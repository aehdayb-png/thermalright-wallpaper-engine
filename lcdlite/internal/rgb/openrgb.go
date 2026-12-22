// Package rgb contains the optional OpenRGB SDK client. It never accesses
// hardware directly; all device I/O is delegated to the OpenRGB server.
package rgb

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

const (
	defaultAddress = "127.0.0.1:6742"
	packetCount = 0
	packetDevice = 1
	packetProtocol = 40
	packetClientName = 50
	packetUpdateLEDs = 1050
	packetUpdateZoneLEDs = 1051
	packetCustomMode = 1100
	maxPacketSize = 8 << 20
)

type Zone struct {
	Name string `json:"name"`
	LEDs uint32 `json:"leds"`
}

type Device struct {
	ID uint32 `json:"id"`
	Name string `json:"name"`
	Vendor string `json:"vendor"`
	Description string `json:"description"`
	LEDs int `json:"leds"`
	Zones []Zone `json:"zones"`
}

type packet struct { device, kind uint32; data []byte }

type Client struct {
	conn net.Conn
	protocol uint32
	devices []Device
	customMode map[uint32]bool
}

func Connect(address string) (*Client, error) {
	if strings.TrimSpace(address)=="" { address=defaultAddress }
	host, _, splitErr := net.SplitHostPort(address)
	if splitErr != nil || (host != "127.0.0.1" && host != "localhost") { return nil, errors.New("OpenRGB SDK must use the local computer (127.0.0.1)") }
	conn, err := net.DialTimeout("tcp", address, 1200*time.Millisecond)
	if err != nil { return nil, fmt.Errorf("OpenRGB SDK is not reachable at %s: %w", address, err) }
	c:=&Client{conn:conn, customMode:make(map[uint32]bool)}
	fail:=func(err error)(*Client,error){ conn.Close(); return nil,err }
	_ = conn.SetDeadline(time.Now().Add(3*time.Second))
	if err=c.write(0,packetClientName,append([]byte("Thermalright Wallpaper Engine"),0)); err!=nil{return fail(err)}
	var pv [4]byte
	binary.LittleEndian.PutUint32(pv[:],1) // Use protocol v1: no ACK stream or v6 metadata.
	if err=c.write(0,packetProtocol,pv[:]); err!=nil{return fail(err)}
	_ = conn.SetReadDeadline(time.Now().Add(3*time.Second))
	p, readErr:=c.read()
	if readErr!=nil { return fail(fmt.Errorf("OpenRGB protocol negotiation: %w",readErr)) }
	if p.kind!=packetProtocol || len(p.data)<4 { return fail(errors.New("OpenRGB returned an invalid protocol negotiation response")) }
	serverProtocol:=binary.LittleEndian.Uint32(p.data[:4])
	c.protocol=serverProtocol
	if c.protocol>1 { c.protocol=1 }
	_ = conn.SetDeadline(time.Now().Add(4*time.Second))
	if err=c.loadDevices(); err!=nil{return fail(err)}
	_ = conn.SetDeadline(time.Time{})
	return c,nil
}

func (c *Client) Ping() error {
	_ = c.conn.SetDeadline(time.Now().Add(time.Second))
	defer c.conn.SetDeadline(time.Time{})
	p,err:=c.request(0,packetCount,nil)
	if err!=nil{return fmt.Errorf("OpenRGB SDK health check: %w",err)}
	if len(p.data)<4{return errors.New("invalid OpenRGB device-count response")}
	return nil
}

func (c *Client) Close() error { if c==nil||c.conn==nil{return nil}; return c.conn.Close() }
func (c *Client) Devices() []Device { return append([]Device(nil),c.devices...) }
func (d Device) Key() string { return d.Vendor + "|" + d.Name + "|" + d.Description }

func (c *Client) write(device,kind uint32,data []byte) error {
	if len(data)>maxPacketSize{return errors.New("OpenRGB packet too large")}
	h:=make([]byte,16); copy(h,"ORGB")
	binary.LittleEndian.PutUint32(h[4:8],device)
	binary.LittleEndian.PutUint32(h[8:12],kind)
	binary.LittleEndian.PutUint32(h[12:16],uint32(len(data)))
	if err:=writeAll(c.conn,h);err!=nil{return err}
	if len(data)>0 { return writeAll(c.conn,data) }
	return nil
}
func writeAll(w io.Writer, data []byte) error {
	for len(data)>0 {
		n,err:=w.Write(data)
		if err!=nil{return err}
		if n==0{return io.ErrShortWrite}
		data=data[n:]
	}
	return nil
}

func (c *Client) read() (packet,error) {
	var p packet
	h:=make([]byte,16)
	if _,err:=io.ReadFull(c.conn,h);err!=nil{return p,err}
	if string(h[:4])!="ORGB"{return p,errors.New("invalid OpenRGB packet header")}
	p.device=binary.LittleEndian.Uint32(h[4:8]);p.kind=binary.LittleEndian.Uint32(h[8:12])
	n:=binary.LittleEndian.Uint32(h[12:16]);if n>maxPacketSize{return p,fmt.Errorf("OpenRGB packet exceeds size limit: %d",n)}
	p.data=make([]byte,n);if n>0{_,err:=io.ReadFull(c.conn,p.data);if err!=nil{return p,err}}
	return p,nil
}
func (c *Client) request(device,kind uint32,data []byte)(packet,error){
	if err:=c.write(device,kind,data);err!=nil{return packet{},err}
	p,err:=c.read();if err!=nil{return p,err}
	if p.kind!=kind{return p,fmt.Errorf("unexpected OpenRGB response %d for request %d",p.kind,kind)}
	return p,nil
}

type cursor struct { b []byte; i int }
func (r *cursor) take(n int)([]byte,error){if n<0||n>len(r.b)-r.i{return nil,io.ErrUnexpectedEOF};v:=r.b[r.i:r.i+n];r.i+=n;return v,nil}
func (r *cursor) u16()(uint16,error){b,e:=r.take(2);if e!=nil{return 0,e};return binary.LittleEndian.Uint16(b),nil}
func (r *cursor) u32()(uint32,error){b,e:=r.take(4);if e!=nil{return 0,e};return binary.LittleEndian.Uint32(b),nil}
func (r *cursor) str() (string,error){n,e:=r.u16();if e!=nil{return "",e};if n>4096{return "",errors.New("OpenRGB string exceeds limit")};b,e:=r.take(int(n));if e!=nil{return "",e};return strings.TrimRight(string(b),"\x00"),nil}
func (c *Client) loadDevices() error {
	p,err:=c.request(0,packetCount,nil);if err!=nil{return fmt.Errorf("request OpenRGB device count: %w",err)}
	if len(p.data)<4{return errors.New("invalid OpenRGB device-count response")}
	n:=binary.LittleEndian.Uint32(p.data[:4]);if n>256{return fmt.Errorf("OpenRGB reported unreasonable device count: %d",n)}
	for i:=uint32(0);i<n;i++{
		var req []byte
		if c.protocol>0{req=make([]byte,4);binary.LittleEndian.PutUint32(req,c.protocol)}
		p,err=c.request(i,packetDevice,req);if err!=nil{return fmt.Errorf("read OpenRGB device %d: %w",i,err)}
		d,err:=parseDevice(i,p.data,c.protocol);if err!=nil{return fmt.Errorf("parse OpenRGB device %d: %w",i,err)}
		c.devices=append(c.devices,d)
	}
	return nil
}
func parseDevice(id uint32,b []byte,protocol uint32)(Device,error){
	r:=&cursor{b:b};var d Device
	d.ID=id
	size,e:=r.u32();if e!=nil{return d,e};if size!=uint32(len(b)){return d,fmt.Errorf("invalid OpenRGB device data size %d (received %d)",size,len(b))}
	if _,e:=r.u32();e!=nil{return d,e} // controller type
	if d.Name,e=r.str();e!=nil{return d,e}
	if protocol>=1{if d.Vendor,e=r.str();e!=nil{return d,e}}
	if d.Description,e=r.str();e!=nil{return d,e}
	if _,e=r.str();e!=nil{return d,e} // version
	if _,e=r.str();e!=nil{return d,e} // serial
	if _,e=r.str();e!=nil{return d,e} // location
	modes,e:=r.u16();if e!=nil{return d,e}
	if _,e=r.u32();e!=nil{return d,e} // active mode
	for i:=0;i<int(modes);i++{
		if _,e=r.str();e!=nil{return d,e}
		if _,e=r.u32();e!=nil{return d,e} // mode value
		for j:=0;j<8;j++{if _,e=r.u32();e!=nil{return d,e}}
		colors,e:=r.u16();if e!=nil{return d,e}
		if _,e=r.take(int(colors)*4);e!=nil{return d,e}
	}
	zones,e:=r.u16();if e!=nil{return d,e}
	if zones>1024{return d,errors.New("too many OpenRGB zones")}
	for i:=0;i<int(zones);i++{
		name,e:=r.str();if e!=nil{return d,e}
		if _,e=r.u32();e!=nil{return d,e} // zone type
		if _,e=r.u32();e!=nil{return d,e} // minimum LEDs
		if _,e=r.u32();e!=nil{return d,e} // maximum LEDs
		count,e:=r.u32();if e!=nil{return d,e}
		matrix,e:=r.u16();if e!=nil{return d,e}
		if _,e=r.take(int(matrix));e!=nil{return d,e}
		d.Zones=append(d.Zones,Zone{Name:name,LEDs:count})
	}
	leds,e:=r.u16();if e!=nil{return d,e};d.LEDs=int(leds)
	for i:=0;i<int(leds);i++{if _,e=r.str();e!=nil{return d,e};if _,e=r.u32();e!=nil{return d,e}}
	colors,e:=r.u16();if e!=nil{return d,e};if _,e=r.take(int(colors)*4);e!=nil{return d,e}
	return d,nil
}

// SetColor applies one color to every LED on a controller, or to one zone.
// It deliberately does not resize zones or alter device configuration.
func (c *Client) SetColor(deviceID uint32, zoneID int, ledCount int, red,green,blue uint8) error {
	if ledCount<1||ledCount>65535{return fmt.Errorf("invalid LED count %d",ledCount)}
	_ = c.conn.SetWriteDeadline(time.Now().Add(time.Second))
	defer c.conn.SetWriteDeadline(time.Time{})
	if !c.customMode[deviceID] { if err:=c.write(deviceID,packetCustomMode,nil);err!=nil{return err}; c.customMode[deviceID]=true }
	color:=uint32(blue)<<16|uint32(green)<<8|uint32(red)
	var data []byte
	if zoneID>=0{
		data=make([]byte,10+4*ledCount)
		binary.LittleEndian.PutUint32(data[:4],uint32(len(data)))
		binary.LittleEndian.PutUint32(data[4:8],uint32(zoneID))
		binary.LittleEndian.PutUint16(data[8:10],uint16(ledCount))
		for i:=0;i<ledCount;i++{binary.LittleEndian.PutUint32(data[10+i*4:],color)}
		return c.write(deviceID,packetUpdateZoneLEDs,data)
	}
	data=make([]byte,6+4*ledCount)
	binary.LittleEndian.PutUint32(data[:4],uint32(len(data)))
	binary.LittleEndian.PutUint16(data[4:6],uint16(ledCount))
	for i:=0;i<ledCount;i++{binary.LittleEndian.PutUint32(data[6+i*4:],color)}
	return c.write(deviceID,packetUpdateLEDs,data)
}
