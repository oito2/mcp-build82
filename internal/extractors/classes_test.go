// Copyright (C) 2026  OITO2
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package extractors

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestExtractClasses_Basic verifies names, FQNs, kinds, extends, implements and root-relative file paths of classes
// found in a classes directory.
func TestExtractClasses_Basic(t *testing.T) {
	dir := t.TempDir()
	mustMkdirAll(t, filepath.Join(dir, "classes", "task"))
	mustWriteFile(t, filepath.Join(dir, "classes", "task", "send_reminders.php"), `<?php
namespace local_test\task;

class send_reminders extends \core\task\scheduled_task {
    public function execute() {}
}
`)
	mustWriteFile(t, filepath.Join(dir, "classes", "event_observer.php"), `<?php
class event_observer implements \some\iface {
    public static function handle() {}
}
`)

	result := ExtractClasses(filepath.Join(dir, "classes"), dir, "**/*.php")
	if len(result.Classes) != 2 {
		t.Fatalf("expected 2 classes, got %d: %+v", len(result.Classes), result.Classes)
	}

	// Classes are sorted by namespace and then name, so the empty namespace comes first.
	first, second := result.Classes[0], result.Classes[1]
	if first.Name != "event_observer" || first.FQN != `\event_observer` {
		t.Errorf("first class mismatch: %+v", first)
	}
	if len(first.Implements) != 1 || first.Implements[0] != `\some\iface` {
		t.Errorf("implements mismatch: %+v", first)
	}

	if second.Name != "send_reminders" || second.FQN != `\local_test\task\send_reminders` {
		t.Errorf("second class mismatch: %+v", second)
	}
	if second.Extends != `\core\task\scheduled_task` {
		t.Errorf("extends mismatch: %+v", second)
	}
	if second.File != "classes/task/send_reminders.php" {
		t.Errorf("expected File relative to root, got %q", second.File)
	}
}

// TestExtractClasses_MultiLineDeclaration verifies that extends and implements clauses split across lines are resolved.
func TestExtractClasses_MultiLineDeclaration(t *testing.T) {
	dir := t.TempDir()
	mustMkdirAll(t, filepath.Join(dir, "classes"))
	mustWriteFile(t, filepath.Join(dir, "classes", "foo.php"), `<?php
class foo extends
    bar implements
    baz, qux
{
    public function x() {}
}
`)

	result := ExtractClasses(filepath.Join(dir, "classes"), dir, "**/*.php")
	if len(result.Classes) != 1 {
		t.Fatalf("expected 1 class, got %d: %+v", len(result.Classes), result.Classes)
	}
	c := result.Classes[0]
	if c.Extends != "bar" {
		t.Errorf("expected multi-line extends to resolve to 'bar', got %q", c.Extends)
	}
	if len(c.Implements) != 2 || c.Implements[0] != "baz" || c.Implements[1] != "qux" {
		t.Errorf("expected multi-line implements ['baz','qux'], got %+v", c.Implements)
	}
}

// TestExtractClasses_DeclarationShapesMoodle5 verifies, for each backend, declaration shapes found
// in Moodle 4.x and 5.x core: an implements list with one name per line and comments between the
// names over more than eight lines, declarations indented inside an if/else, a namespace statement
// on the opening-tag line, and a braced namespace block.
func TestExtractClasses_DeclarationShapesMoodle5(t *testing.T) {
	files := map[string]string{
		"provider.php": `<?php
namespace core_message\privacy;

class provider implements
    // The messaging subsystem contains data.
    \core_privacy\local\metadata\provider,

    // The messaging subsystem provides all the messages at user context.
    \core_privacy\local\request\subsystem\provider,

    // This plugin has some sitewide user preferences to export.
    \core_privacy\local\request\user_preference_provider,

    // This plugin is capable of determining which users have data within it.
    \core_privacy\local\request\core_userlist_provider
{
}
`,
		"scope.php": `<?php
namespace core\router\scope;

if (interface_exists(\Other\ScopeEntityInterface::class)) {
    interface scope_entity_interface extends \Other\ScopeEntityInterface {
    }
} else {
    interface scope_entity_interface {
    }
}
`,
		"svg.php": "<?php namespace RedeyeVentures\\GeoPattern;\n\nclass SVG {\n}\n",
		"braced.php": `<?php
namespace core_course\test {
    class mock_hooks {
    }
}
`,
	}
	want := map[string][]string{
		`\core_message\privacy\provider`: {
			`\core_privacy\local\metadata\provider`, `\core_privacy\local\request\subsystem\provider`,
			`\core_privacy\local\request\user_preference_provider`, `\core_privacy\local\request\core_userlist_provider`,
		},
		`\core\router\scope\scope_entity_interface`: nil,
		`\RedeyeVentures\GeoPattern\SVG`:            nil,
		`\core_course\test\mock_hooks`:              nil,
	}

	for _, backend := range extractorBackends {
		t.Run(backendLabel(backend), func(t *testing.T) {
			t.Setenv("BUILD82_EXTRACTOR_BACKEND", backend)
			dir := t.TempDir()
			mustMkdirAll(t, filepath.Join(dir, "classes"))
			for name, content := range files {
				mustWriteFile(t, filepath.Join(dir, "classes", name), content)
			}

			got := map[string][]string{}
			for _, c := range ExtractClasses(filepath.Join(dir, "classes"), dir, "**/*.php").Classes {
				got[c.FQN] = c.Implements
			}
			for fqn, impl := range want {
				g, ok := got[fqn]
				if !ok {
					t.Errorf("class %s not found; got %v", fqn, got)
					continue
				}
				if !slices.Equal(g, impl) {
					t.Errorf("%s implements = %q, want %q", fqn, g, impl)
				}
			}
			if len(got) != len(want) {
				t.Errorf("got %d classes %v, want %d", len(got), got, len(want))
			}
		})
	}
}

// TestExtractClasses_AllKinds verifies that abstract classes, interfaces, traits and enums are all detected.
func TestExtractClasses_AllKinds(t *testing.T) {
	dir := t.TempDir()
	mustMkdirAll(t, filepath.Join(dir, "classes"))
	mustWriteFile(t, filepath.Join(dir, "classes", "kinds.php"), `<?php
abstract class my_abstract {}
interface my_interface {}
trait my_trait {}
enum my_enum {}
`)

	result := ExtractClasses(filepath.Join(dir, "classes"), dir, "**/*.php")
	if len(result.Classes) != 4 {
		t.Fatalf("expected 4 declarations, got %d: %+v", len(result.Classes), result.Classes)
	}
	kinds := map[string]ClassKind{}
	for _, c := range result.Classes {
		kinds[c.Name] = c.Kind
	}
	if kinds["my_abstract"] != "abstract class" || kinds["my_interface"] != "interface" ||
		kinds["my_trait"] != "trait" || kinds["my_enum"] != "enum" {
		t.Errorf("kind mismatch: %+v", kinds)
	}
}

// TestParseRenamedClassesPhp verifies that `::class` references and quoted strings are normalized to class names.
func TestParseRenamedClassesPhp(t *testing.T) {
	dir := t.TempDir()
	mustMkdirAll(t, filepath.Join(dir, "db"))
	content := `<?php
$renamedclasses = [
    'block_test' => \block_test\output\main::class,
    'block_test_old_helper' => 'block_test\\helper',
];`
	mustWriteFile(t, filepath.Join(dir, "db", "renamedclasses.php"), content)

	renamed := ParseRenamedClassesPhp(filepath.Join(dir, "db", "renamedclasses.php"))
	if len(renamed) != 2 {
		t.Fatalf("expected 2 renamed classes, got %d: %+v", len(renamed), renamed)
	}
	if renamed[0].OldName != "block_test" || renamed[0].NewName != `block_test\output\main` {
		t.Errorf("entry 0 mismatch: %+v", renamed[0])
	}
	if renamed[1].OldName != "block_test_old_helper" || renamed[1].NewName != `block_test\helper` {
		t.Errorf("entry 1 mismatch: %+v", renamed[1])
	}
}

// TestParseRenamedClassesPhp_MissingFile verifies that a missing file yields nil.
func TestParseRenamedClassesPhp_MissingFile(t *testing.T) {
	if got := ParseRenamedClassesPhp("/nonexistent/db/renamedclasses.php"); got != nil {
		t.Errorf("expected nil for a missing file, got %+v", got)
	}
}

// TestExtractPluginClasses_IncludesRenamedClasses verifies that the renamed-class map is attached to the plugin extraction.
func TestExtractPluginClasses_IncludesRenamedClasses(t *testing.T) {
	dir := t.TempDir()
	mustMkdirAll(t, filepath.Join(dir, "classes"))
	mustMkdirAll(t, filepath.Join(dir, "db"))
	mustWriteFile(t, filepath.Join(dir, "db", "renamedclasses.php"), `<?php
$renamedclasses = ['local_test_old' => \local_test\helper::class];`)

	extraction := ExtractPluginClasses(dir)
	if len(extraction.RenamedClasses) != 1 || extraction.RenamedClasses[0].OldName != "local_test_old" {
		t.Errorf("expected renamed classes to be attached, got %+v", extraction.RenamedClasses)
	}
}

// TestExtractClasses_TreesitterBackendParity verifies that both backends return the same class for
// a namespaced abstract class with a multi-line extends/implements declaration.
func TestExtractClasses_TreesitterBackendParity(t *testing.T) {
	dir := t.TempDir()
	mustMkdirAll(t, filepath.Join(dir, "classes"))
	mustWriteFile(t, filepath.Join(dir, "classes", "foo.php"), `<?php
namespace local_test;

abstract class foo extends
    bar implements
    baz, qux
{
    public function x() {}
}
`)

	t.Setenv("BUILD82_EXTRACTOR_BACKEND", "")
	regexResult := ExtractClasses(filepath.Join(dir, "classes"), dir, "**/*.php")
	t.Setenv("BUILD82_EXTRACTOR_BACKEND", "treesitter")
	tsResult := ExtractClasses(filepath.Join(dir, "classes"), dir, "**/*.php")

	if len(regexResult.Classes) != 1 || len(tsResult.Classes) != 1 {
		t.Fatalf("expected 1 class each: regex=%+v treesitter=%+v", regexResult.Classes, tsResult.Classes)
	}
	if !phpClassEqual(regexResult.Classes[0], tsResult.Classes[0]) {
		t.Errorf("class mismatch: regex=%+v treesitter=%+v", regexResult.Classes[0], tsResult.Classes[0])
	}
}

// phpClassEqual reports whether `a` and `b` are equal field by field; PhpClass cannot be compared
// with == because of its Implements slice.
func phpClassEqual(a, b PhpClass) bool {
	if a.Name != b.Name || a.Namespace != b.Namespace || a.FQN != b.FQN || a.Kind != b.Kind ||
		a.File != b.File || a.Extends != b.Extends || len(a.Implements) != len(b.Implements) {
		return false
	}
	for i := range a.Implements {
		if a.Implements[i] != b.Implements[i] {
			return false
		}
	}
	return true
}

// assertPhpClassParity fails the test unless the regex class `regex` and the tree-sitter class `ts`
// with FQN `fqn` agree on every field. An Implements difference is only logged, because the regex
// backend can truncate a multi-line implements clause.
func assertPhpClassParity(t *testing.T, fqn string, regex, ts PhpClass) {
	t.Helper()
	if regex.Name != ts.Name || regex.Namespace != ts.Namespace || regex.FQN != ts.FQN ||
		regex.Kind != ts.Kind || regex.File != ts.File || regex.Extends != ts.Extends {
		t.Errorf("class %q mismatch (non-implements fields): regex=%+v treesitter=%+v", fqn, regex, ts)
		return
	}
	implementsEqual := len(regex.Implements) == len(ts.Implements)
	if implementsEqual {
		for i := range regex.Implements {
			if regex.Implements[i] != ts.Implements[i] {
				implementsEqual = false
				break
			}
		}
	}
	if !implementsEqual {
		t.Logf("class %q Implements differs (the backends parse the implements list differently): regex=%v treesitter=%v", fqn, regex.Implements, ts.Implements)
	}
}

// TestExtractClasses_TreesitterBackendParity_RealFiles compares both backends on the core
// lib/classes tree of each available Moodle installation (realMoodleRoots, 4.x and 5.x): both must
// find the same set of classes (matched by FQN) and agree on each one. Installations that are not
// available are skipped.
func TestExtractClasses_TreesitterBackendParity_RealFiles(t *testing.T) {
	for _, name := range realMoodleRoots {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(realMoodle(name), "lib", "classes")
			if _, err := os.Stat(root); err != nil {
				t.Skipf("real Moodle fixture tree not available: %v", err)
			}

			t.Setenv("BUILD82_EXTRACTOR_BACKEND", "")
			regexResult := ExtractClasses(root, root, "**/*.php")
			t.Setenv("BUILD82_EXTRACTOR_BACKEND", "treesitter")
			tsResult := ExtractClasses(root, root, "**/*.php")

			regexByFQN := make(map[string]PhpClass, len(regexResult.Classes))
			for _, c := range regexResult.Classes {
				regexByFQN[c.FQN] = c
			}
			tsByFQN := make(map[string]PhpClass, len(tsResult.Classes))
			for _, c := range tsResult.Classes {
				tsByFQN[c.FQN] = c
			}

			for fqn, rc := range regexByFQN {
				tc, ok := tsByFQN[fqn]
				if !ok {
					t.Errorf("class %q found by regex but not treesitter", fqn)
					continue
				}
				assertPhpClassParity(t, fqn, rc, tc)
			}
			for fqn := range tsByFQN {
				if _, ok := regexByFQN[fqn]; !ok {
					t.Errorf("class %q found by treesitter but not regex", fqn)
				}
			}
		})
	}
}

// TestParseRenamedClassesPhp_TreesitterBackendParity_RealFiles compares both backends on every
// db/renamedclasses.php of the available Moodle installations. The test is skipped when none is
// found.
func TestParseRenamedClassesPhp_TreesitterBackendParity_RealFiles(t *testing.T) {
	var checked int
	for _, name := range realMoodleRoots {
		root := filepath.Join(realMoodleDir(), name)
		if _, err := os.Stat(root); err != nil {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Base(path) != "renamedclasses.php" {
				return nil
			}
			checked++

			t.Setenv("BUILD82_EXTRACTOR_BACKEND", "")
			regexResult := ParseRenamedClassesPhp(path)
			t.Setenv("BUILD82_EXTRACTOR_BACKEND", "treesitter")
			tsResult := ParseRenamedClassesPhp(path)

			// Compare by OldName rather than by position: the regex key pattern cannot match an old
			// class name containing a namespace separator, so tree-sitter may find more entries.
			regexByOld := make(map[string]RenamedClass, len(regexResult))
			for _, r := range regexResult {
				regexByOld[r.OldName] = r
			}
			tsByOld := make(map[string]RenamedClass, len(tsResult))
			for _, r := range tsResult {
				tsByOld[r.OldName] = r
			}
			for old, rc := range regexByOld {
				tc, ok := tsByOld[old]
				if !ok {
					t.Errorf("%s: renamed class %q found by regex but not treesitter (unexpected)", path, old)
					continue
				}
				if rc != tc {
					t.Errorf("%s: renamed class %q mismatch: regex=%+v treesitter=%+v", path, old, rc, tc)
				}
			}
			for old := range tsByOld {
				if _, ok := regexByOld[old]; !ok {
					t.Logf("%s: renamed class %q found by treesitter but not regex (the backends differ on renamed-class detection)", path, old)
				}
			}
			return nil
		})
	}
	if checked == 0 {
		t.Skip("no db/renamedclasses.php files found across real Moodle installations")
	}
}

// TestExtractClasses_SkipsSymlinkedFiles verifies, for each backend, that a symlinked *.php file
// is skipped even when its target lies outside the scanned tree.
func TestExtractClasses_SkipsSymlinkedFiles(t *testing.T) {
	for _, backend := range extractorBackends {
		t.Run(backendLabel(backend), func(t *testing.T) {
			t.Setenv("BUILD82_EXTRACTOR_BACKEND", backend)

			dir := t.TempDir()
			classesDir := filepath.Join(dir, "classes")
			mustMkdirAll(t, classesDir)
			mustWriteFile(t, filepath.Join(classesDir, "real.php"), "<?php\nclass real_class {}\n")

			outside := t.TempDir()
			secret := filepath.Join(outside, "secret.php")
			mustWriteFile(t, secret, "<?php\nclass secret_leaked_class {}\n")
			if err := os.Symlink(secret, filepath.Join(classesDir, "leaked.php")); err != nil {
				t.Fatalf("symlink: %v", err)
			}

			extraction := ExtractClasses(classesDir, dir, "**/*.php")
			var names []string
			for _, c := range extraction.Classes {
				names = append(names, c.Name)
			}
			if !containsStr(names, "real_class") {
				t.Errorf("expected real_class present, got %v", names)
			}
			if containsStr(names, "secret_leaked_class") {
				t.Errorf("expected the symlinked file's class to be skipped, got %v", names)
			}
		})
	}
}

// containsStr reports whether `needle` is an element of `haystack`.
func containsStr(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}

// TestExtractClasses_IgnoresClassesInsideBlockCommentsAndHeredocs verifies that a "class Foo {"
// line inside a block comment or a heredoc body is not reported; only the real class is.
func TestExtractClasses_IgnoresClassesInsideBlockCommentsAndHeredocs(t *testing.T) {
	dir := t.TempDir()
	mustMkdirAll(t, filepath.Join(dir, "classes"))
	mustWriteFile(t, filepath.Join(dir, "classes", "mixed.php"), `<?php
namespace local_test;

class real_class {
    public function x() {}
}

/*
class commented_out_class {
    public function y() {}
}
*/

$sample = <<<PHP
class heredoc_class {
    public function z() {}
}
PHP;
`)

	result := ExtractClasses(filepath.Join(dir, "classes"), dir, "**/*.php")
	if len(result.Classes) != 1 {
		t.Fatalf("expected only the real class, got %d: %+v", len(result.Classes), result.Classes)
	}
	if result.Classes[0].Name != "real_class" {
		t.Errorf("expected real_class, got %+v", result.Classes[0])
	}
}

// TestExtractClasses_BlockCommentAndHeredocStrippingPreservesUnrelatedCode verifies that strings
// containing "/*" or "<<<" do not start a comment or heredoc, so a class declared after a
// comment and a heredoc is still found.
func TestExtractClasses_BlockCommentAndHeredocStrippingPreservesUnrelatedCode(t *testing.T) {
	dir := t.TempDir()
	mustMkdirAll(t, filepath.Join(dir, "classes"))
	mustWriteFile(t, filepath.Join(dir, "classes", "afterward.php"), `<?php
// A line comment mentioning /* and <<<NOTREAL is not a real comment or heredoc start.
$note = "this string contains /* and <<<NOTREAL literally";

/* a block comment */
$sample = <<<EOT
just some text
EOT;

class after_all {
    public function ok() {}
}
`)

	result := ExtractClasses(filepath.Join(dir, "classes"), dir, "**/*.php")
	if len(result.Classes) != 1 || result.Classes[0].Name != "after_all" {
		t.Fatalf("expected exactly 1 class (after_all), got %d: %+v", len(result.Classes), result.Classes)
	}
}

// TestGetClassFQNs_Sorted verifies that FQNs are returned in sorted order.
func TestGetClassFQNs_Sorted(t *testing.T) {
	fqns := GetClassFQNs(ClassesExtraction{Classes: []PhpClass{{FQN: `\z`}, {FQN: `\a`}}})
	if fqns[0] != `\a` || fqns[1] != `\z` {
		t.Errorf("expected sorted FQNs, got %v", fqns)
	}
}

// TestStripCommentsAndHeredocs_Attributes verifies that a PHP 8 attribute is not treated as a
// comment: a quote inside it keeps string tracking in sync, and real comments are still blanked.
func TestStripCommentsAndHeredocs_Attributes(t *testing.T) {
	in := "#[Attr('it')]\nclass A {}\n// class B {}\n# class C {}\n"
	got := stripCommentsAndHeredocs(in)
	if !strings.Contains(got, "#[Attr('it')]") || !strings.Contains(got, "class A {}") {
		t.Errorf("attribute or class lost: %q", got)
	}
	if strings.Contains(got, "class B") || strings.Contains(got, "class C") {
		t.Errorf("comments not blanked: %q", got)
	}
}

// TestStripCommentsAndHeredocs_HeredocCloser verifies that a heredoc ends only at a line holding
// its identifier, optionally indented and not followed by an identifier character, so a line
// starting with a longer identifier stays inside the body.
func TestStripCommentsAndHeredocs_HeredocCloser(t *testing.T) {
	src := "<?php\n$a = <<<EOT\nclass inside_body {}\nEOTX class still_body {}\n  EOT;\nclass after_heredoc {}\n"
	got := stripCommentsAndHeredocs(src)
	if strings.Contains(got, "inside_body") || strings.Contains(got, "still_body") {
		t.Errorf("heredoc body not blanked:\n%s", got)
	}
	if !strings.Contains(got, "  EOT;\nclass after_heredoc {}") {
		t.Errorf("text after the closing identifier must be kept:\n%s", got)
	}
	if len(got) != len(src) {
		t.Errorf("length changed: %d, want %d", len(got), len(src))
	}
}

// TestStripCommentsAndHeredocs_LargeHeredocIsLinear verifies that a heredoc with many lines is
// blanked in time linear in its size; searching for the closer from every line start is quadratic.
func TestStripCommentsAndHeredocs_LargeHeredocIsLinear(t *testing.T) {
	var b strings.Builder
	b.WriteString("<?php\n$a = <<<EOT\n")
	for i := 0; i < 50000; i++ {
		b.WriteString("some heredoc text line\n")
	}
	b.WriteString("EOT;\nclass after_heredoc {}\n")

	start := time.Now()
	got := stripCommentsAndHeredocs(b.String())
	elapsed := time.Since(start)
	if !strings.Contains(got, "class after_heredoc") {
		t.Fatal("the class after the heredoc was blanked")
	}
	if limit := time.Second * raceSlowdown; elapsed > limit {
		t.Errorf("blanking took %s, over the %s bound", elapsed, limit)
	}
}
