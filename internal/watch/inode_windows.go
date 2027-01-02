package watch

import "io/fs"

// inode is 0, as the number of the file is not known: Windows tells it only of
// a file that is open, and there are too many to open each.
func inode(fs.FileInfo) uint64 { return 0 }
