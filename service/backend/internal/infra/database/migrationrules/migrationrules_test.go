package migrationrules

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestContractViolations(t *testing.T) {
	const up = "-- +goose Up\n"
	for name, tt := range map[string]struct {
		sql  string
		want []string
	}{
		"new table":             {up + `CREATE TABLE a (id int NOT NULL, CONSTRAINT a_pk PRIMARY KEY (id));`, nil},
		"nullable column":       {up + `ALTER TABLE a ADD COLUMN b text;`, nil},
		"column with a default": {up + `ALTER TABLE a ADD COLUMN b int NOT NULL DEFAULT 0;`, nil},
		"plain index":           {up + `CREATE INDEX a_b ON a (b);`, nil},
		"backfill":              {up + `UPDATE a SET b = c;`, nil},
		"constraint on a new table": {up + `CREATE TABLE a (id int);
			ALTER TABLE a ADD CONSTRAINT a_id CHECK (id > 0);`, nil},
		"unique index on a new table": {up + `CREATE TABLE a (id int); CREATE UNIQUE INDEX a_id ON a (id);`, nil},
		"only in the Down section": {up + `CREATE TABLE a (id int);
			-- +goose Down
			DROP TABLE a;`, nil},
		"only in a comment": {up + `-- we don't DROP COLUMN here
			ALTER TABLE a ADD COLUMN b text;`, nil},
		"marked": {up + `-- shop:contract nothing reads b since release 12
			ALTER TABLE a DROP COLUMN b;`, nil},

		"marker without a reason": {up + `-- shop:contract
			ALTER TABLE a DROP COLUMN b;`, []string{"DROP COLUMN"}},
		"drop column":       {up + `ALTER TABLE a DROP COLUMN b;`, []string{"DROP COLUMN"}},
		"lower case":        {up + `alter table a drop column b;`, []string{"DROP COLUMN"}},
		"drop table":        {up + `DROP TABLE a;`, []string{"DROP TABLE"}},
		"rename column":     {up + `ALTER TABLE a RENAME COLUMN b TO c;`, []string{"RENAME"}},
		"rename table":      {up + `ALTER TABLE a RENAME TO b;`, []string{"RENAME"}},
		"set not null":      {up + `ALTER TABLE a ALTER COLUMN b SET NOT NULL;`, []string{"SET NOT NULL"}},
		"type change":       {up + `ALTER TABLE a ALTER COLUMN b TYPE bigint;`, []string{"a column type change"}},
		"set data type":     {up + `ALTER TABLE a ALTER b SET DATA TYPE bigint;`, []string{"a column type change"}},
		"granting truncate": {up + `GRANT TRUNCATE ON a TO b;`, nil},
		"truncate":          {up + `TRUNCATE a;`, []string{"TRUNCATE"}},
		"delete":            {up + `DELETE FROM a WHERE b;`, []string{"DELETE"}},
		"not null without a default": {up + `ALTER TABLE a ADD COLUMN b int NOT NULL;`,
			[]string{"a NOT NULL column without DEFAULT"}},
		"second column without a default": {up + `ALTER TABLE a ADD COLUMN b int DEFAULT 0, ADD COLUMN c int NOT NULL;`,
			[]string{"a NOT NULL column without DEFAULT"}},
		"constraint on an existing table": {up + `ALTER TABLE a ADD CONSTRAINT a_b CHECK (b > 0);`,
			[]string{"ADD CONSTRAINT on an existing table"}},
		"unique index on an existing table": {up + `CREATE UNIQUE INDEX a_b ON a (b);`,
			[]string{"CREATE UNIQUE INDEX on an existing table"}},
		"concurrent unique index": {up + `CREATE UNIQUE INDEX CONCURRENTLY a_b ON a (b);`,
			[]string{"CREATE UNIQUE INDEX on an existing table"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := ContractViolations(tt.sql); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// The base's own migrations follow the rules.
func TestBaseMigrationsFollowTheExpandContractRules(t *testing.T) {
	Check(t, filepath.Join(".."), nil)
}
