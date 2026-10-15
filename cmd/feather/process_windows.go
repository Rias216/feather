//go:build windows

package main

import (
	"fmt"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var processOwnership struct {
	sync.Once
	job windows.Handle
	err error
}

// ownProcesses puts Feather and all subsequently created descendants into one
// lifetime job. The sole, noninheritable handle belongs to this process. Windows
// closes it even after Task Manager End task or a crash, terminating remaining
// descendants, including descendants whose immediate parent has already exited.
// Per-app jobs may be nested inside this job on supported Windows versions.
//
// Keep the handle open until process exit: closing it earlier would terminate
// Feather itself before its normal session/profile cleanup could finish. This
// controls ownership and cleanup; Task Manager chooses its own visual grouping.
func ownProcesses() error {
	processOwnership.Do(func() {
		processOwnership.job, processOwnership.err = newProcessLifetimeJob(windows.CurrentProcess())
	})
	return processOwnership.err
}

func newProcessLifetimeJob(process windows.Handle) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("create process lifetime job: %w", err)
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err == nil {
		err = windows.AssignProcessToJobObject(job, process)
	}
	if err != nil {
		windows.CloseHandle(job)
		return 0, fmt.Errorf("own process tree: %w", err)
	}
	return job, nil
}
