package language

import "regexp"

var jvm = Language{
	Name: "gradle test", Probe: []string{"gradle", "--version"}, Tools: []string{"gradle"}, Marks: []string{"build.gradle", "build.gradle.kts", "pom.xml"}, Exts: []string{".java", ".kt", ".kts"},
	NoneRan: regexp.MustCompile(`No tests found`),
}
