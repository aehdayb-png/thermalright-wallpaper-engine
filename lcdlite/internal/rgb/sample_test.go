package rgb

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestSampleJPEGFindsDominantColor(t *testing.T) {
	im:=image.NewRGBA(image.Rect(0,0,320,180))
	for y:=0;y<180;y++ { for x:=0;x<320;x++ {
		im.Set(x,y,color.RGBA{R:240,G:24,B:18,A:255})
	} }
	var b bytes.Buffer
	if err:=jpeg.Encode(&b,im,&jpeg.Options{Quality:90});err!=nil{t.Fatal(err)}
	r,g,bl,err:=SampleJPEG(b.Bytes())
	if err!=nil{t.Fatal(err)}
	if r<220||g>45||bl>40 {t.Fatalf("sampled unexpected color #%02x%02x%02x",r,g,bl)}
}

func TestSampleJPEGRejectsInvalidInput(t *testing.T) {
	if _,_,_,err:=SampleJPEG([]byte("not jpeg"));err==nil {t.Fatal("expected decode error")}
}
