package language

import "regexp"

var jvm = Language{
	Name: "gradle test", Probe: []string{"gradle", "--version"}, Marks: []string{"build.gradle", "build.gradle.kts", "pom.xml"}, Exts: []string{".java", ".kt", ".kts"},
	NoneRan: regexp.MustCompile(`No tests found`),
}
