package wrap

// want +1 `link \[a link in a test file\] breaks across comment lines`
// A comment in a test file is checked as a comment in any other file is, so [a link in a test
// file] is reported.
//
// [a link in a test file]: https://example.com/test
