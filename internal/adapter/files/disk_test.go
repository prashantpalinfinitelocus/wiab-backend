package files

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiskPutsUnderRootOnly(t *testing.T) {
	root := t.TempDir()
	d, err := NewDisk(root)
	require.NoError(t, err)
	require.NoError(t, d.Put(context.Background(), "claims/u/a/id-front.jpg", []byte("x"), "image/jpeg"))
	got, err := os.ReadFile(filepath.Join(root, "claims/u/a/id-front.jpg"))
	require.NoError(t, err)
	assert.Equal(t, "x", string(got))
	for _, bad := range []string{"", "../escape", "claims/../../x", "/"} {
		assert.Error(t, d.Put(context.Background(), bad, []byte("x"), ""), bad)
	}
}
