package lean

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lean-docs/lean/pkg/ir"
	"github.com/stretchr/testify/require"
)

func TestDOCXCorpusRoundTrip(t *testing.T) {
	walkCorpus(t, nil)
}

func walkCorpus(t *testing.T, exercise func(*testing.T, *ir.Document)) {
	for _, root := range []string{"testdata", os.Getenv("LEAN_DOCX_REFERENCE_LAYOUTS")} {
		if root == "" {
			continue
		}
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.EqualFold(filepath.Ext(path), ".docx") {
				return err
			}
			name, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			t.Run(filepath.Base(root)+"/"+filepath.ToSlash(name), func(t *testing.T) {
				t.Parallel()
				data, err := os.ReadFile(path)
				require.NoError(t, err)
				d, r, err := OpenDOCX(data)
				require.NoError(t, err)
				switch filepath.ToSlash(name) {
				case "fixtures/ooxml/libreoffice/float-left.docx", "fixtures/ooxml/libreoffice/float-right.docx", "fixtures/ooxml/libreoffice/mixednumberings.docx", "fixtures/ooxml/python-docx/shp-inline-shape-access.docx", "fixtures/ooxml/reference/poi/60316.docx", "fixtures/ooxml/reference/poi/delins.docx", "poi/60316.docx", "poi/delins.docx":
					require.False(t, r.Editable)
					t.Log(r.Unsupported)
					_, _, err = SaveDOCX(d)
					require.ErrorIs(t, err, ErrUnsupportedDocument)
				default:
					require.True(t, r.Editable, r.Unsupported)
					if exercise != nil {
						exercise(t, d)
						return
					}
					out, saved, err := SaveDOCX(d)
					require.NoError(t, err, saved.Unsupported)
					_, after, err := OpenDOCX(out)
					require.NoError(t, err)
					require.True(t, after.Editable, after.Unsupported)
				}
			})
			return nil
		})
		require.NoError(t, err)
	}
}
