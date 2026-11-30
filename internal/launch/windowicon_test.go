package launch

import (
	"testing"
	"unsafe"

	"github.com/zzl/go-win32api/v2/win32"
)

func TestPropertyStore_構造体の配置(t *testing.T) {
	var pv propVariant
	if unsafe.Sizeof(pv) != unsafe.Sizeof(win32.PROPVARIANT{}) || unsafe.Offsetof(pv.p) != 8 {
		t.Fatalf("PROPVARIANT: size=%d pointer=%d", unsafe.Sizeof(pv), unsafe.Offsetof(pv.p))
	}
	if unsafe.Sizeof(propertyKey{}) != unsafe.Sizeof(win32.PROPERTYKEY{}) {
		t.Fatalf("PROPERTYKEY: size=%d", unsafe.Sizeof(propertyKey{}))
	}
}
