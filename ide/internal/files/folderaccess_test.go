package files

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A write refused while Windows' controlled folder access is on says so and
// what to do; "permission denied" alone left the user to guess, as Windows
// gives no other sign than its own notification.
func TestARefusedWriteNamesControlledFolderAccess(t *testing.T) {
	refused := fmt.Errorf("open notes.md: %w", fs.ErrPermission)
	for _, on := range []bool{false, true} {
		was := blockedByFolderAccess
		blockedByFolderAccess = func() bool { return on }
		err := fsError(refused)
		blockedByFolderAccess = was
		pe, ok := err.(*proto.Error)
		if !ok || pe.Code != proto.CodeInvalid {
			t.Fatalf("on=%v: %v", on, err)
		}
		if names := strings.Contains(pe.Message, "Allow an app through Controlled folder access"); names != on {
			t.Errorf("on=%v: %q", on, pe.Message)
		}
	}
}
