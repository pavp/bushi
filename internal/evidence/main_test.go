package evidence

import (
	"os"
	"testing"

	"github.com/pavp/bushi/internal/testgit"
)

func TestMain(m *testing.M) {
	testgit.PreferReal()
	os.Exit(m.Run())
}
