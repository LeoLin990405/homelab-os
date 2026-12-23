package main

import "homelab-agent/internal/drive"

func isProtectedDrivePath(root driveFileRoot, base, target string) bool {
	return drive.IsProtectedDrivePath(toDriveRoot(root), base, target)
}

func protectedEntry(root driveFileRoot, dir, name string) bool {
	return drive.ProtectedEntry(toDriveRoot(root), dir, name)
}

func writableDriveDir(rootID, rel string) (driveFileRoot, string, string, string, int, string) {
	root, base, dir, clean, status, msg := drive.WritableDriveDir(toDriveRoots(allowedDriveRoots), rootID, rel, mountedPaths())
	return fromDriveRoot(root), base, dir, clean, status, msg
}

func driveWriteRestriction(root driveFileRoot, base, dir, clean string, mounts map[string]bool) (int, string) {
	return drive.DriveWriteRestriction(toDriveRoot(root), base, dir, clean, mounts)
}

func containsMount(dir string, mounts map[string]bool) bool {
	return drive.ContainsMount(dir, mounts)
}
