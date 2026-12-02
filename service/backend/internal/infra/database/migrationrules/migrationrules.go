// Package migrationrules checks goose migrations against the expand/contract rules: during a
// deploy the old version serves on the new schema, and the previous release is the rollback target.
// It reads SQL only; the data rules (write only what the previous release can read, backfills copy)
// can't be checked here.
//
// A contract migration that was split over two releases carries `-- <project>:contract <reason>`
// (any lower-case prefix, e.g. `-- shop:contract nothing reads b since release 12`).
package migrationrules

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	contractMarker = regexp.MustCompile(`(?m)^[ \t]*--[ \t]*[a-z0-9_-]+:contract[ \t]+\S`)
	lineComment    = regexp.MustCompile(`--[^\n]*`)
	spaces         = regexp.MustCompile(`\s+`)
	createdTable   = regexp.MustCompile(`CREATE TABLE (?:IF NOT EXISTS )?([^\s(]+)`)
	alteredTable   = regexp.MustCompile(`^ALTER TABLE (?:IF EXISTS )?(?:ONLY )?(\S+)`)
	uniqueIndex    = regexp.MustCompile(`CREATE UNIQUE INDEX .*? ON (?:ONLY )?([^\s(]+)`)
	alwaysContract = []struct {
		pattern *regexp.Regexp
		name    string
	}{
		{regexp.MustCompile(`\bDROP COLUMN\b`), "DROP COLUMN"},
		{regexp.MustCompile(`\bDROP TABLE\b`), "DROP TABLE"},
		{regexp.MustCompile(`\bRENAME\b`), "RENAME"},
		{regexp.MustCompile(`\bSET NOT NULL\b`), "SET NOT NULL"},
		{regexp.MustCompile(`\bALTER (?:COLUMN )?\S+ (?:SET DATA )?TYPE\b`), "a column type change"},
		{regexp.MustCompile(`(?:^|; *)TRUNCATE\b`), "TRUNCATE"},
		{regexp.MustCompile(`(?:^|; *)DELETE FROM\b`), "DELETE"},
	}
)

// upSection is the Up part of a goose file, without comments, in upper case with single spaces.
func upSection(sql string) string {
	up, _, _ := strings.Cut(sql, "-- +goose Down")
	up = lineComment.ReplaceAllString(up, "")
	return strings.ToUpper(strings.TrimSpace(spaces.ReplaceAllString(up, " ")))
}

// ContractViolations names what in the migration needs a contract release. A marked migration has
// been looked at, so it returns nothing.
func ContractViolations(sql string) []string {
	if contractMarker.MatchString(sql) {
		return nil
	}

	var found []string
	up := upSection(sql)
	for _, rule := range alwaysContract {
		if rule.pattern.MatchString(up) {
			found = append(found, rule.name)
		}
	}

	created := map[string]bool{}
	for _, match := range createdTable.FindAllStringSubmatch(up, -1) {
		created[match[1]] = true
	}
	for statement := range strings.SplitSeq(up, ";") {
		statement = strings.TrimSpace(statement)
		for _, column := range strings.Split(statement, "ADD COLUMN")[1:] {
			if strings.Contains(column, "NOT NULL") && !strings.Contains(column, "DEFAULT") {
				found = append(found, "a NOT NULL column without DEFAULT")
			}
		}
		if table := alteredTable.FindStringSubmatch(statement); table != nil &&
			strings.Contains(statement, "ADD CONSTRAINT") && !created[table[1]] {
			found = append(found, "ADD CONSTRAINT on an existing table")
		}
		if index := uniqueIndex.FindStringSubmatch(statement); index != nil && !created[index[1]] {
			found = append(found, "CREATE UNIQUE INDEX on an existing table")
		}
	}
	return found
}

// Check walks root for `migrations/*.sql` files and fails t for every one that needs a contract
// release but has no marker. exempt lists paths relative to root (slash-separated) written before
// the rules were adopted; never add to it later. Call it from one test in the service:
//
//	func TestMigrationsFollowTheExpandContractRules(t *testing.T) {
//		migrationrules.Check(t, filepath.Join("..", ".."), nil)
//	}
func Check(t testing.TB, root string, exempt []string) {
	t.Helper()
	seen := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Base(filepath.Dir(path)) != "migrations" || filepath.Ext(path) != ".sql" {
			return err
		}
		seen++
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		sql, err := os.ReadFile(path) //nolint:gosec // reads repo-local migrations/*.sql files
		if err != nil {
			return err
		}
		found := ContractViolations(string(sql))
		if len(found) > 0 && !slices.Contains(exempt, name) {
			t.Errorf("%s: %s. This breaks the old version during a deploy (general rules, \"Databases and migrations\"): "+
				"split it over two releases, then mark it `-- <project>:contract <reason>`", name, strings.Join(found, ", "))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen == 0 {
		t.Fatal("found no migrations")
	}
}
