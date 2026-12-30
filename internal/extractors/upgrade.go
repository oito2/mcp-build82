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
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/oito2/mcp-build82/internal/extractors/tsbackend"
	"github.com/oito2/mcp-build82/internal/moodletype"
	"github.com/oito2/mcp-build82/internal/phparray"
	"github.com/oito2/mcp-build82/internal/phpdoc"
	"github.com/oito2/mcp-build82/internal/phptypes"
)

// UpgradeStep and UpgradeExtraction alias the phptypes types of the same name.
type UpgradeStep = phptypes.UpgradeStep
type UpgradeExtraction = phptypes.UpgradeExtraction

// upgradeFnPattern matches the declaration of the xmldb_<component>_upgrade() function.
var upgradeFnPattern = regexp.MustCompile(`function\s+xmldb_\w+_upgrade\s*\(`)

// functionBodyBounds returns the byte range [start, end) of the body of the
// xmldb_<component>_upgrade() function in `content`, without the outer braces. ok is false when
// the function or its closing brace is not found.
func functionBodyBounds(content string) (start, end int, ok bool) {
	loc := upgradeFnPattern.FindStringIndex(content)
	if loc == nil {
		return 0, 0, false
	}
	braceStart := strings.Index(content[loc[0]:], "{")
	if braceStart == -1 {
		return 0, 0, false
	}
	braceStart += loc[0]

	closing := phparray.FindBalancedEnd(content, braceStart, '{', '}')
	if closing == -1 {
		return 0, 0, false
	}
	return braceStart + 1, closing, true
}

// Patterns used to describe upgrade steps: an inline comment on the step's if line (group 1 is
// its `//` marker and text) and an xmldb_table reference.
var (
	stepInlineCommentPattern = regexp.MustCompile(`if\s*\([^)]+\)\s*\{?\s*(//.*)`)
	xmldbTableRefPattern     = regexp.MustCompile(`new\s+xmldb_table\s*\(\s*['"]([^'"]+)['"]`)
)

// extractDescription returns a short description of an upgrade step from `ifLine` (the text of its
// if line) and `block` (its body), each given with its copy from stripCommentsAndHeredocs
// (`strippedIfLine`, `strippedBlock`, same offsets). It uses, in order, an inline `//` comment on
// the if line, the first `new xmldb_table('name')` reference outside comments as
// "xmldb_table: name", or the first `//` comment in the block, and returns "" when none exists. A
// `//` counts as a comment only when stripCommentsAndHeredocs blanked it, so the `//` of a URL in a
// string is not taken for one.
func extractDescription(ifLine, strippedIfLine, block, strippedBlock string) string {
	if m := stepInlineCommentPattern.FindStringSubmatchIndex(ifLine); m != nil && isBlanked(strippedIfLine, m[2]) {
		return phpdoc.CommentSummary(lineCommentText(ifLine[m[2]:m[3]]))
	}
	if m := xmldbTableRefPattern.FindStringSubmatch(strippedBlock); m != nil {
		return "xmldb_table: " + m[1]
	}
	for i := 0; ; {
		j := strings.Index(block[i:], "//")
		if j < 0 {
			return ""
		}
		i += j
		if isBlanked(strippedBlock, i) {
			end := strings.IndexByte(block[i:], '\n')
			if end < 0 {
				end = len(block) - i
			}
			return phpdoc.CommentSummary(lineCommentText(block[i : i+end]))
		}
		i += 2
	}
}

// isBlanked reports whether stripCommentsAndHeredocs replaced the byte at offset `i` of the
// original text with filler, that is whether `stripped` holds a space there.
func isBlanked(stripped string, i int) bool {
	return i < len(stripped) && stripped[i] == ' '
}

// lineCommentText returns the text of the `//` comment `comment` without its marker and
// surrounding whitespace.
func lineCommentText(comment string) string {
	return strings.TrimSpace(strings.TrimPrefix(comment, "//"))
}

// ParseUpgradePhp parses the version-gated steps of the xmldb_<component>_upgrade() function in the
// db/upgrade.php file at `filePath`, sorted by ascending version (a ten-digit version, optionally
// with a decimal part). Steps are located by locateUpgradeSteps, the locator ParseUpgradeOperations
// uses, in the text with comments and heredoc bodies blanked out (stripCommentsAndHeredocs, which keeps every offset), so a
// commented-out step is not reported and a quote inside a heredoc cannot hide the steps after it;
// descriptions are read from the original text at the same offsets. It returns nil when the file
// cannot be read, and an empty extraction when the function is not found.
func ParseUpgradePhp(filePath string) *UpgradeExtraction {
	if useTreesitter() {
		return tsbackend.ParseUpgradePhp(filePath)
	}
	content, err := readFileCapped(filePath)
	if err != nil {
		return nil
	}
	s := string(content)
	stripped := stripCommentsAndHeredocs(s)

	bodyStart, bodyEnd, ok := functionBodyBounds(stripped)
	if !ok {
		return &UpgradeExtraction{File: filePath, Steps: []UpgradeStep{}}
	}
	steps := []UpgradeStep{}
	for _, step := range locateUpgradeSteps(stripped) {
		if step.start < bodyStart || step.bodyEnd > bodyEnd {
			continue // outside the upgrade function
		}
		// The if line, from the `if` to the end of its line, read from the original text so an
		// inline comment on it is kept.
		lineEnd := len(s)
		if n := strings.IndexByte(s[step.bodyStart:], '\n'); n != -1 {
			lineEnd = step.bodyStart + n
		}
		blockStart, blockEnd := step.bodyStart-1, step.bodyEnd+1
		steps = append(steps, UpgradeStep{
			Version: step.version,
			Description: extractDescription(s[step.start:lineEnd], stripped[step.start:lineEnd],
				s[blockStart:blockEnd], stripped[blockStart:blockEnd]),
		})
	}

	sort.SliceStable(steps, func(i, j int) bool {
		return moodletype.UpgradeVersionLess(steps[i].Version, steps[j].Version)
	})

	return &UpgradeExtraction{File: filePath, Steps: steps}
}

// ExtractPluginUpgrade parses `pluginPath`/db/upgrade.php. It returns nil when that file cannot be
// read.
func ExtractPluginUpgrade(pluginPath string) *UpgradeExtraction {
	return ParseUpgradePhp(filepath.Join(pluginPath, "db", "upgrade.php"))
}

// GetUpgradeVersions returns the step versions of `e` in their existing order. It returns nil when
// `e` is nil, which is the case for a plugin without db/upgrade.php.
func GetUpgradeVersions(e *UpgradeExtraction) []string {
	if e == nil {
		return nil
	}
	versions := make([]string, len(e.Steps))
	for i, s := range e.Steps {
		versions[i] = s.Version
	}
	return versions
}
