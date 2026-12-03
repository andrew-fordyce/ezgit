// clone.go - `ezgit clone`: download a copy of an existing repository (e.g. from GitHub).
//
//	ezgit clone                                   ask for the URL and the folder name
//	ezgit clone https://github.com/you/proj.git   download it into a new folder called proj
//	ezgit clone <url> my-folder                   download it into my-folder instead
//	ezgit clone <url> -b develop                  start on the develop branch instead of the default
//
// Cloning copies every commit and branch, checks out the default branch, and saves the URL as a
// remote called 'origin', so pull and push know where to go afterwards.
package main

// runClone is `ezgit clone [-b branch] [url] [folder]`. Returns the exit code.
func runClone(args []string) int {
	fs, o := flagsFor("clone", "[url]", "[folder]")
	branchFlag := fs.String("b", "", "branch to check out after cloning (default: the repository's default branch)")
	pos, code, ok := parseFlags(fs, args)
	if !ok {
		return code
	}
	url := ""
	folder := ""
	if pos < len(args) {
		url = args[pos]
		pos++
	}
	if pos < len(args) {
		folder = args[pos]
		pos++
	}
	if pos < len(args) {
		errBlock("Error: too many arguments. Run `ezgit clone --help` for usage.")
		return 1
	}
	if url == "" {
		url = prompt("Enter the repository URL to clone (e.g. https://github.com/you/proj.git): ")
	}
	if folder == "" {
		folder = prompt("Enter the folder name to clone into: ")
	}
	return 0
}
