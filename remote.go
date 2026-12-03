// remote.go - `ezgit remote`: see which remotes (copies of this repository on a server, such as
// GitHub) are set up, and add a new one.
//
//	ezgit remote                          list the remotes and their URLs
//	ezgit remote add                      add a remote, asking for its name and URL
//	ezgit remote add origin https://...   add the remote 'origin' with that URL
//
// A remote is just a saved name for a URL, so you can type `origin` instead of the whole address.