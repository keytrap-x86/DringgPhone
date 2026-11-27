package present

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

// CORE-660: state_view never emits the icons reserved for history rows and
// the multi-call badge. Lock remains a declared, unused semantic variant.
func TestStateViewKeepsContextSpecificIconsOutOfItsTable(t *testing.T) {
	for _, st := range []domain.CallState{domain.CallIdle, domain.CallDialing, domain.CallIncoming, domain.CallRinging, domain.CallConnecting, domain.CallActive, domain.CallEnded, 99} {
		for _, media := range []domain.MediaState{domain.MediaInactive, domain.MediaActive, domain.MediaLocalHold, domain.MediaRemoteHold, domain.MediaError, 99} {
			for _, direction := range []domain.CallDirection{domain.DirectionOutgoing, domain.DirectionIncoming, domain.DirectionUnset} {
				for _, status := range []int32{0, 200, 404, 480, 486, 487, 500, 600, 603} {
					for flags := 0; flags < 8; flags++ {
						p := CallPresentation(en, CallPresentationInput{State: st, Media: media, Direction: direction, SipStatus: status, Muted: flags&1 != 0, WasConnected: flags&2 != 0, Transferred: flags&4 != 0, Reason: "reason"})
						switch p.Icon.Icon {
						case IconLock, IconPhoneDown, IconPhoneOutgoing, IconSpeakerOff:
							t.Fatalf("state table used context-specific icon %v", p.Icon)
						}
					}
				}
			}
		}
	}
	if MakeHistoryRow(en, domain.HistoryEntry{Direction: domain.DirectionOutgoing}, TimeContext{}).Icon != IconPhoneOutgoing || MakeHistoryRow(en, domain.HistoryEntry{Direction: domain.DirectionIncoming}, TimeContext{}).Icon != IconPhoneDown {
		t.Fatal("history lost its context-specific icons")
	}
	if StateFor(en, domain.CallInfo{ID: 1, State: domain.CallActive, Media: domain.MediaActive}, domain.None[domain.CallID]()).Icon != StaticIcon(IconSpeakerOff) {
		t.Fatal("unfocused call badge lost SpeakerOff")
	}
	identifiers := 0
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == "IconLock" {
				identifiers++
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if identifiers != 1 {
		t.Fatalf("IconLock must have only its enum declaration, found%d references", identifiers)
	}
}
