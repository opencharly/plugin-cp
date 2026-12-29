package cp

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/opencharly/plugin-cp/params"
	"github.com/opencharly/sdk"
	"github.com/opencharly/spec/callerror"
	"github.com/opencharly/spec/spec"
)

// runCp copies between here and the deployment with core's `copy` (D-ROLE-7, D-VENUE-6), which carries one tar
// archive: the driver of the deployment reads or writes the files there, and this command those here.
func runCp(ctx context.Context, c sdk.Command, a params.CpArg) error {
	from, fromThere := strings.CutPrefix(string(a.From), ":")
	to, toThere := strings.CutPrefix(string(a.To), ":")
	if fromThere == toThere {
		return callerror.Errorf("invalid", "one of the two paths is in the deployment, and that one starts with a colon: charly cp web notes.txt :/srv/")
	}
	there := to
	if fromThere {
		there = from
	}
	if !path.IsAbs(there) {
		return callerror.Errorf("invalid", "the path %q in the deployment is not absolute", ":"+there)
	}
	exec, err := sdk.ExecutorForInvoke(ctx, Module)
	if err != nil {
		return fmt.Errorf("reach the host service: %w", err)
	}
	resolved, err := exec.Project(ctx, string(a.Deployment))
	if err != nil {
		return err
	}
	key := "kind:" + string(resolved.Kind)
	if fromThere {
		if path.Clean(from) == "/" {
			return callerror.Errorf("invalid", "the whole file system of a deployment cannot be copied")
		}
		target := here(c, to)
		if info, err := os.Stat(target); strings.HasSuffix(to, "/") && (err != nil || !info.IsDir()) {
			return callerror.Errorf("not_found", "%s is no directory", to)
		}
		return copyFrom(ctx, exec, key, a.Deployment, path.Clean(from), target)
	}
	return copyInto(ctx, exec, key, a.Deployment, here(c, from), to)
}

// here is a path of this side: a relative one is below the directory the command was typed in.
func here(c sdk.Command, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(c.Directory, p)
}

// copyInto sends source. A target that ends with a slash is the directory it goes into, under its own name; any other
// target is the new name of the copy.
func copyInto(ctx context.Context, exec *sdk.Executor, key string, identity spec.Ref, source, target string) error {
	directory, name := path.Clean(target), filepath.Base(source)
	if !strings.HasSuffix(target, "/") {
		directory, name = path.Split(directory)
		directory = path.Clean(directory)
	}
	if name == "/" || name == "" { // the root of this machine, or a target such as :/. that is the root of the deployment
		return callerror.Errorf("invalid", "the copy of %s to %q has no name that it could have", source, ":"+target)
	}
	source, err := filepath.EvalSymlinks(source) // what a link leads to is copied, under the name of the link
	if err != nil {
		return err
	}
	archive, write := io.Pipe()
	defer func() { _ = archive.Close() }()                              // so that pack ends when nobody reads any more
	go func() { _ = write.CloseWithError(pack(write, source, name)) }() // it never fails, and Copy answers what pack did
	return exec.Copy(ctx, key, spec.CopyRequest{Identity: identity, Into: spec.AbsPath(directory)}, sdk.Terminal{Input: archive})
}

// copyFrom gets source and puts it at target, or under its own name into it when that is a directory.
func copyFrom(ctx context.Context, exec *sdk.Executor, key string, identity spec.Ref, source, target string) error {
	return unpack(target, path.Base(source), func(archive io.Writer) error {
		return exec.Copy(ctx, key, spec.CopyRequest{Identity: identity, From: spec.AbsPath(source)}, sdk.Terminal{Output: archive})
	})
}
