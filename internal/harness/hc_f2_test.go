package harness

import "testing"

func TestF2PiProcessIdentityStableAcrossTitleChange(t *testing.T) {
	before := processIdentity("/opt/node/bin/node", "56519090", "140729555663328", "pi", "node", "MainThread", "node")
	after := processIdentity("/opt/node/bin/node", "56519090", "140729555663328", "pi", "node", "pi", "pi")
	if before != after {
		t.Fatalf("pi identity changed across title transition: %s != %s", before, after)
	}
	// A different process start (starttime) or exec (startstack) must not match.
	if processIdentity("/opt/node/bin/node", "56519091", "140729555663328", "pi", "node", "pi", "pi") == after {
		t.Fatal("starttime change produced same identity")
	}
	if processIdentity("/opt/node/bin/node", "56519090", "140729555663329", "pi", "node", "pi", "pi") == after {
		t.Fatal("startstack change produced same identity")
	}
	// Non-pi agents keep foreground name/argv sensitivity.
	if processIdentity("/opt/node/bin/node", "56519090", "140729555663328", "claude", "node", "node", "node") == before {
		t.Fatal("non-pi agent identity was normalized")
	}
}
