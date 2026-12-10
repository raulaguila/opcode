package evaluation

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// The autonomy cases are long tasks a live model must finish alone; here
// each check must fail on the seed files and accept a correct solution, so a
// pass in a live run means the agent did the work.
func TestAutonomyCasesLoadAndTheirChecksTellWorkFromNone(t *testing.T) {
	suite, _, err := Load("testdata/autonomy.json")
	require.NoError(t, err)
	require.Len(t, suite.Cases, 4)
	solved := map[string]map[string]string{
		"autonomy_build_from_spec":          {"data/a.csv": "sku,qty\nx,1" /* no final newline: still two lines */, "data/b.csv": "sku,qty\ny,2\n", "data/c.csv": "sku,qty\nz,3\n", "report.txt": "3\n"},
		"autonomy_decides_without_a_person": {"config.txt": "database=sqlite\n"},
	}
	for i := 1; i <= 10; i++ {
		if solved["autonomy_multi_file_rename"] == nil {
			solved["autonomy_multi_file_rename"] = map[string]string{}
		}
		solved["autonomy_multi_file_rename"][filepath.Join("svc", "user"+strconv.Itoa(i)+".txt")] = "result := loadUser(id)\n"
	}
	var index string
	for i := 1; i <= 12; i++ {
		index += fmt.Sprintf("part%02d K%03d\r\n", i, i*37%1000) // a Windows line end still counts
	}
	solved["autonomy_long_reading_survives_compaction"] = map[string]string{"index.txt": index}
	for _, c := range suite.Cases {
		for name, command := range c.Checks {
			root := t.TempDir()
			write := func(files map[string]string) {
				for path, body := range files {
					require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o700))
					require.NoError(t, os.WriteFile(filepath.Join(root, path), []byte(body), 0o600))
				}
			}
			check := func() error {
				cmd := exec.Command("/bin/sh", "-c", command)
				cmd.Dir = root
				return cmd.Run()
			}
			write(c.Files)
			require.Error(t, check(), "%s/%s passes before any work", c.ID, name)
			write(solved[c.ID])
			require.NoError(t, check(), "%s/%s rejects a correct solution", c.ID, name)
		}
	}
}
