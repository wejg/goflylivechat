package tools

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestImportSql(t *testing.T) {
	tool := ImportSqlTool{SqlPath: filepath.Join(t.TempDir(), "missing.sql")}
	if err := tool.ImportSql(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing file before opening a database, got %v", err)
	}
}
