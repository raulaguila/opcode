package diff

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPatchRejectsMalformedSections(t *testing.T) {
	for _, body := range []string{"", "*** Update File: a\n*** Bogus", "*** Update File: a\n@@bad", "*** Update File: a\n@@\n a", "*** Update File: a\n@@\n a\n b\n*** End of File", "*** Delete File: a\n*** End Patch\n*** Add File: b\n+ignored"} {
		_, _, err := TextToPatch("*** Begin Patch\n"+body+"\n*** End Patch", map[string]string{"a": "a"})
		require.Error(t, err, body)
	}
}
func TestPatchLeadingIndentationIsHighFuzz(t *testing.T) {
	_, fuzz, err := TextToPatch("*** Begin Patch\n*** Update File: a\n@@\n-old\n+new\n*** End Patch", map[string]string{"a": "    old"})
	require.NoError(t, err)
	require.Greater(t, fuzz, 3)
}
