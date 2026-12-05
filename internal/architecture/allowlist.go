package architecture

// knownImportViolations are existing layer crossings, as
// "<file> -> <imported package>". Remove an entry when the code is fixed;
// never add one.
var knownImportViolations = map[string]bool{}

// oversizedFiles are production Go files above maxFileLines, with the line
// count they may not exceed. Shrink the number as a file is split; delete the
// entry once the file is under the limit.
var oversizedFiles = map[string]int{}
