package main

import "syscall"

// noatime opens a file for reading with no change of its time of access,
// so the disk keeps no time of a fetch on a mount with relatime.
const noatime = syscall.O_NOATIME
