package android

import (
	"encoding/binary"
	"testing"
)

func TestScrcpyControlEncoding(t *testing.T) {
	pkt := EncodeTouch(actionDown, pointerGenericFinger, 500, 1200, 1080, 2400)
	if pkt[0] != typeInjectTouchEvent || pkt[1] != actionDown {
		t.Fatalf("bad touch header: %v", pkt[:2])
	}
	if int64(binary.BigEndian.Uint64(pkt[2:10])) != pointerGenericFinger {
		t.Fatal("bad pointer id")
	}
	if binary.BigEndian.Uint32(pkt[10:14]) != 500 || binary.BigEndian.Uint32(pkt[14:18]) != 1200 {
		t.Fatal("bad touch coords")
	}
	if binary.BigEndian.Uint16(pkt[18:20]) != 1080 || binary.BigEndian.Uint16(pkt[20:22]) != 2400 {
		t.Fatal("bad touch screen size")
	}
	if binary.BigEndian.Uint16(pkt[22:24]) != 0xFFFF {
		t.Fatal("expected full pressure on down")
	}
	up := EncodeTouch(actionUp, pointerGenericFinger, 500, 1200, 1080, 2400)
	if binary.BigEndian.Uint16(up[22:24]) != 0 {
		t.Fatal("expected zero pressure on up")
	}

	k := EncodeKey(actionDown, 66)
	if k[0] != typeInjectKeycode || binary.BigEndian.Uint32(k[2:6]) != 66 {
		t.Fatal("bad key packet")
	}

	cb := EncodeSetClipboard(42, "你好世界", true)
	if cb[0] != typeSetClipboard || binary.BigEndian.Uint64(cb[1:9]) != 42 || cb[9] != 1 {
		t.Fatal("bad clipboard header")
	}
	if string(cb[14:]) != "你好世界" {
		t.Fatalf("bad clipboard UTF-8 payload: %q", string(cb[14:]))
	}
}

func TestParseUIAutomatorAndFindElement(t *testing.T) {
	sample := `<?xml version='1.0' encoding='UTF-8' standalone='yes'?>
<hierarchy rotation="0">
  <node index="0" visible-to-user="false" text="Hidden" bounds="[0,0][100,100]" clickable="true" enabled="true"/>
  <node index="1" text="" content-desc="&quot;设置&quot;有 1 条通知" resource-id="com.android.launcher:id/icon" class="android.widget.TextView" clickable="true" enabled="true" bounds="[100,200][300,400]"/>
  <node index="2" text="微信" resource-id="id/wx" class="android.widget.TextView" clickable="true" enabled="true" bounds="[400,200][600,400]"/>
</hierarchy>`
	els, err := ParseUIAutomatorXML(sample, 1080, 2400)
	if err != nil {
		t.Fatalf("ParseUIAutomatorXML err: %v", err)
	}
	if len(els) != 2 {
		t.Fatalf("expected 2 visible elements, got %d: %+v", len(els), els)
	}
	if el := FindElement(els, "设置"); el == nil || el.CX != 200 || el.CY != 300 {
		t.Fatalf("expected ColorOS prefix match for 设置, got %+v", el)
	}
	if el := FindElement(els, "微信"); el == nil || el.CX != 500 || el.CY != 300 {
		t.Fatalf("expected exact match for 微信, got %+v", el)
	}
	if el := FindElement(els, "Hidden"); el != nil {
		t.Fatalf("hidden node should not match: %+v", el)
	}
}
