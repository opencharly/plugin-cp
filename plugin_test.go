package cp

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/opencharly/sdk"
	"github.com/opencharly/sdk/plugintest"
	"github.com/opencharly/spec/callerror"
	pb "github.com/opencharly/spec/proto"
	"github.com/opencharly/spec/spec"
)

// fakeCore answers `project` for the deployment app, of kind pod, and `copy` with the files below root, which it reads
// and writes with the machine's own tar, as a driver does (D-VENUE-6).
type fakeCore struct {
	pb.UnimplementedCharlyServer
	copies sync.WaitGroup // those under way: one goes on for a moment when the command has already ended
	scene
}

// scene is what fakeCore has for a case.
type scene struct {
	root  string
	sends []byte // an archive to answer with, in place of the files
	cut   bool   // the copy fails after half of what it sends
	asked []string
}

// plays gives fakeCore its next scene, once no copy of the last one is under way.
func (c *fakeCore) plays(next scene) {
	c.copies.Wait()
	c.scene = next
}

func (c *fakeCore) Project(_ context.Context, in *pb.ProjectInput) (*pb.ProjectOutput, error) {
	var request struct {
		Identity string `json:"identity"`
	}
	if err := json.Unmarshal(in.GetProject(), &request); err != nil {
		return nil, err
	}
	if request.Identity != "app" {
		return nil, callerror.Answer(callerror.Errorf("not_found", "no node %s", request.Identity))
	}
	answer, err := json.Marshal(spec.Resolved{Kind: "pod", Digest: spec.Digest("sha256:" + strings.Repeat("a", 64))})
	return &pb.ProjectOutput{Project: answer}, err
}

func (c *fakeCore) Copy(stream pb.Charly_CopyServer) error {
	c.copies.Add(1)
	defer c.copies.Done()
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	var header spec.CallHeader
	var request spec.CopyRequest
	if err := errors.Join(json.Unmarshal(first.GetHeaderJson(), &header), json.Unmarshal(first.GetInputJson(), &request)); err != nil {
		return err
	}
	c.asked = append(c.asked, string(header.Key)+" "+string(first.GetInputJson()))
	if request.Into != "" {
		return c.into(stream, filepath.Join(c.root, string(request.Into)))
	}
	at := filepath.Join(c.root, string(request.From))
	data := c.sends
	if data == nil {
		if _, err := os.Lstat(at); err != nil {
			return callerror.Answer(callerror.Errorf("not_found", "%s is not there", request.From))
		}
		if at, err = filepath.EvalSymlinks(at); err != nil { // the archive of a link is that of what it leads to, as podman's is
			return err
		}
		if data, err = exec.Command("tar", "-c", "-C", filepath.Dir(at), filepath.Base(at)).Output(); err != nil {
			return err
		}
	}
	if c.cut {
		data = data[:len(data)/2]
	}
	arm := `{"chunk":{"stream":"stdout","data":"` + base64.StdEncoding.EncodeToString(data) + `"}}`
	if err := stream.Send(&pb.TerminalFrame{StreamJson: []byte(arm)}); err != nil {
		return err
	}
	if c.cut {
		return callerror.Answer(callerror.Errorf("unavailable", "the deployment went away"))
	}
	return nil
}

// into unpacks what comes only when all of it has arrived.
func (c *fakeCore) into(stream pb.Charly_CopyServer, directory string) error {
	var data bytes.Buffer
	for {
		frame, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		var arm spec.StreamWire
		if err := json.Unmarshal(frame.GetStreamJson(), &arm); err != nil {
			return err
		}
		part, err := base64.StdEncoding.DecodeString(string(arm.Chunk.Data))
		if err != nil {
			return err
		}
		data.Write(part)
	}
	if _, err := os.Stat(directory); err != nil {
		return callerror.Answer(callerror.Errorf("not_found", "the directory is not there"))
	}
	for archive := tar.NewReader(bytes.NewReader(data.Bytes())); ; {
		h, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" {
			return errors.New(h.Name + " says who owns it here")
		}
	}
	run := exec.Command("tar", "-x", "-C", directory)
	run.Stdin = &data
	return run.Run()
}

// ran drives the `run` row of the plugin in directory with the words of `charly cp`, and returns what the command printed
// on stderr and its exit status.
func ran(t *testing.T, plugin pb.CharlyClient, directory, deployment, from, to string) (stderr string, status int) {
	t.Helper()
	header := []byte(`{"call_id":"` + strings.Repeat("a", 32) + `","key":"subcommand:cp","project":"sha256:` + strings.Repeat("b", 64) + `","deadline":"1m"}`)
	var out, errs strings.Builder
	err := sdk.NewInProcExecutor(plugin, "").RunCommand(sdk.ContextWithCallHeader(t.Context(), header), "subcommand:cp",
		spec.RunInput{Config: spec.Opaque{"deployment": deployment, "from": from, "to": to}, Directory: spec.Directory(directory), Format: "text"},
		sdk.CommandIO{Stdout: &out, Stderr: &errs})
	var exit *sdk.ExitCodeError
	switch {
	case errors.As(err, &exit):
		status = exit.Code
	case err != nil:
		t.Fatal(err)
	}
	if out.String() != "" {
		t.Errorf("the command printed %q", out.String())
	}
	return errs.String(), status
}

func write(t *testing.T, at, content string, mode os.FileMode) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, []byte(content), 0o600), os.Chmod(at, mode)); err != nil {
		t.Fatal(err)
	}
}

// temp is a directory for the test, which may hold directories that forbid writing.
func temp(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	t.Cleanup(func() {
		if out, err := exec.Command("chmod", "-R", "u+w", directory).CombinedOutput(); err != nil {
			t.Errorf("%v: %s", err, out)
		}
	})
	return directory
}

// tree lists what is below directory: each path with its mode, and what a file holds or where a link leads.
func tree(t *testing.T, directory string) string {
	t.Helper()
	var lines []string
	err := filepath.Walk(directory, func(at string, info os.FileInfo, err error) error {
		if err != nil || at == directory {
			return err
		}
		held := ""
		switch {
		case info.Mode().IsRegular():
			data, err := os.ReadFile(at)
			if err != nil {
				return err
			}
			held = " " + string(data)
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(at)
			if err != nil {
				return err
			}
			lines = append(lines, strings.TrimPrefix(at, directory+"/")+" -> "+link)
			return nil
		}
		lines = append(lines, strings.TrimPrefix(at, directory+"/")+" "+info.Mode().String()+held)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}

// sides are a directory here and a new root of the deployment that core answers for, each with the same file and directory.
func sides(t *testing.T, core *fakeCore) (here string) {
	t.Helper()
	here, there := temp(t), temp(t)
	for _, side := range []string{here, filepath.Join(there, "srv")} {
		write(t, filepath.Join(side, "note"), "n", 0o640)
		write(t, filepath.Join(side, "site/run.sh"), "r", 0o755)
		if err := errors.Join(os.Symlink("run.sh", filepath.Join(side, "site/link")), os.Symlink("site", filepath.Join(side, "alias")), os.Chmod(filepath.Join(side, "site"), 0o555)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(there, "in"), 0o755); err != nil {
		t.Fatal(err)
	}
	core.plays(scene{root: there})
	return here
}

const site = " dr-xr-xr-x\nD/link -> run.sh\nD/run.sh -rwxr-xr-x r"

func siteAs(name string) string { return name + strings.ReplaceAll(site, "D", name) }

// TestCp runs each case with the one plugin, which core starts once too.
func TestCp(t *testing.T) {
	core := &fakeCore{}
	plugin := plugintest.Start(t, "./cmd/serve", core)
	for _, c := range []struct {
		name string
		run  func(*testing.T, *fakeCore, pb.CharlyClient)
	}{
		{"CopyIntoADeployment", copyIntoADeployment},
		{"CopyFromADeployment", copyFromADeployment},
		{"AFileIsReplacedAndADirectoryIsNot", aFileIsReplacedAndADirectoryIsNot},
		{"WhatCannotBeCopiedIsSaid", whatCannotBeCopiedIsSaid},
		{"ASpecialFileIsNotCopied", aSpecialFileIsNotCopied},
		{"ACopyThatBreaksLeavesNothing", aCopyThatBreaksLeavesNothing},
		{"AnArchiveStaysInItsPlace", anArchiveStaysInItsPlace},
		{"AHardLinkInTheCopyStaysOne", aHardLinkInTheCopyStaysOne},
		{"ADirectoryNobodyEntersIsCopied", aDirectoryNobodyEntersIsCopied},
	} {
		t.Run(c.name, func(t *testing.T) { c.run(t, core, plugin) })
	}
}

func copyIntoADeployment(t *testing.T, core *fakeCore, plugin pb.CharlyClient) {
	for _, c := range []struct{ from, to, request, there string }{
		{"note", ":/in/", "/in", "note -rw-r----- n"},
		{"note", ":/in/new", "/in", "new -rw-r----- n"},
		{"./site", ":/in/", "/in", siteAs("site")},
		{"site/", ":/in/www", "/in", siteAs("www")},
		{"alias", ":/in/", "/in", siteAs("alias")},
	} {
		here := sides(t, core)
		if errs, status := ran(t, plugin, here, "app", c.from, c.to); status != 0 || errs != "" {
			t.Errorf("%s %s: status %d, %q", c.from, c.to, status, errs)
		}
		if got := tree(t, filepath.Join(core.root, "in")); got != c.there {
			t.Errorf("%s %s: in the deployment is\n%s\nwant\n%s", c.from, c.to, got, c.there)
		}
		if len(core.asked) != 1 || core.asked[0] != `kind:pod {"identity":"app","into":"`+c.request+`"}` {
			t.Errorf("%s %s: core was asked %q", c.from, c.to, core.asked)
		}
	}
}

func copyFromADeployment(t *testing.T, core *fakeCore, plugin pb.CharlyClient) {
	for _, c := range []struct{ from, to, request, here string }{
		{":/srv/note", ".", "/srv/note", "note -rw-r----- n"},
		{":/srv/note", "new", "/srv/note", "new -rw-r----- n"},
		{":/srv/site", ".", "/srv/site", siteAs("site")},
		{":/srv/site/", "www", "/srv/site", siteAs("www")},
		{":/srv/alias", ".", "/srv/alias", siteAs("alias")},
	} {
		sides(t, core)
		here := temp(t)
		if errs, status := ran(t, plugin, here, "app", c.from, c.to); status != 0 || errs != "" {
			t.Errorf("%s %s: status %d, %q", c.from, c.to, status, errs)
		}
		if got := tree(t, here); got != c.here {
			t.Errorf("%s %s: here is\n%s\nwant\n%s", c.from, c.to, got, c.here)
		}
		if len(core.asked) != 1 || core.asked[0] != `kind:pod {"identity":"app","from":"`+c.request+`"}` {
			t.Errorf("%s %s: core was asked %q", c.from, c.to, core.asked)
		}
	}
}

// aFileIsReplacedAndADirectoryIsNot: a file that is there gives way to the copy, a directory is kept.
func aFileIsReplacedAndADirectoryIsNot(t *testing.T, core *fakeCore, plugin pb.CharlyClient) {
	here := sides(t, core)
	write(t, filepath.Join(here, "note"), "old", 0o600)
	if errs, status := ran(t, plugin, here, "app", ":/srv/note", "note"); status != 0 {
		t.Fatalf("status %d, %q", status, errs)
	}
	if got, err := os.ReadFile(filepath.Join(here, "note")); err != nil || string(got) != "n" {
		t.Errorf("the file holds %q, %v", got, err)
	}
	before := tree(t, here)
	if errs, status := ran(t, plugin, here, "app", ":/srv/site", "."); status != 1 || !strings.Contains(errs, "is there already and is a directory") {
		t.Errorf("status %d, %q", status, errs)
	}
	if after := tree(t, here); after != before {
		t.Errorf("a refused copy left\n%s\nwant\n%s", after, before)
	}
}

func whatCannotBeCopiedIsSaid(t *testing.T, core *fakeCore, plugin pb.CharlyClient) {
	for _, c := range []struct {
		deployment, from, to, says string
		asks                       int
	}{
		{"app", "note", "new", "one of the two paths is in the deployment", 0},
		{"app", ":/srv/note", ":/in/", "one of the two paths is in the deployment", 0},
		{"app", "note", ":in/", `the path ":in/" in the deployment is not absolute`, 0},
		{"nope", "note", ":/in/", "no node nope", 0},
		{"app", "gone", ":/in/", "gone: no such file or directory", 0},
		{"app", "/", ":/in/", `the copy of / to ":/in/" has no name that it could have`, 0},
		{"app", "note", ":/.", `to ":/." has no name that it could have`, 0},
		{"app", "note", ":/", "", 1},
		{"app", "note", ":/gone/", "the directory is not there", 1},
		{"app", ":/", "all", "the whole file system of a deployment cannot be copied", 0},
		{"app", ":/srv/gone", ".", "/srv/gone is not there", 1},
		{"app", ":/srv/note", "gone/", "gone/ is no directory", 0},
		{"app", ":/srv/note", "note/", "note/ is no directory", 0},
		{"app", ":/srv/note", "gone/new", "gone: no such file or directory", 0},
	} {
		here := sides(t, core)
		before := tree(t, here)
		errs, status := ran(t, plugin, here, c.deployment, c.from, c.to)
		if (status == 0) != (c.says == "") || !strings.Contains(errs, c.says) || len(core.asked) != c.asks {
			t.Errorf("%s %s %s: status %d, %q, core was asked %q", c.deployment, c.from, c.to, status, errs, core.asked)
		}
		if after := tree(t, here); after != before {
			t.Errorf("%s %s: here is\n%s\nwant\n%s", c.from, c.to, after, before)
		}
	}
}

// aSpecialFileIsNotCopied: the reason is the one of this side, and the deployment gets no part of the directory.
func aSpecialFileIsNotCopied(t *testing.T, core *fakeCore, plugin pb.CharlyClient) {
	sides(t, core)
	here := temp(t)
	write(t, filepath.Join(here, "d/a"), "a", 0o644)
	if out, err := exec.Command("mkfifo", filepath.Join(here, "d/pipe")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	errs, status := ran(t, plugin, here, "app", "d", ":/in/")
	if status != 1 || !strings.Contains(errs, "d/pipe is no file, directory or symbolic link") {
		t.Errorf("status %d, %q", status, errs)
	}
	if got := tree(t, filepath.Join(core.root, "in")); got != "" {
		t.Errorf("the deployment has %s", got)
	}
}

// aCopyThatBreaksLeavesNothing: what arrived of it is no copy (D-VENUE-6).
func aCopyThatBreaksLeavesNothing(t *testing.T, core *fakeCore, plugin pb.CharlyClient) {
	sides(t, core)
	core.cut = true
	here := temp(t)
	if errs, status := ran(t, plugin, here, "app", ":/srv/site", "."); status != 1 || !strings.Contains(errs, "the deployment went away") {
		t.Errorf("status %d, %q", status, errs)
	}
	if got := tree(t, here); got != "" {
		t.Errorf("here is\n%s", got)
	}
}

// anArchiveStaysInItsPlace: a deployment decides what it sends, so nothing in an archive reaches a file outside of
// the copy.
func anArchiveStaysInItsPlace(t *testing.T, core *fakeCore, plugin pb.CharlyClient) {
	outside := filepath.Join(t.TempDir(), "outside")
	write(t, filepath.Join(outside, "f"), "mine", 0o644)
	file := func(name string) tar.Header {
		return tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: 3}
	}
	link := func(name, to string, kind byte) tar.Header {
		return tar.Header{Name: name, Linkname: to, Typeflag: kind, Mode: 0o777}
	}
	directory := tar.Header{Name: "d/", Typeflag: tar.TypeDir, Mode: 0o755}
	for what, c := range map[string]struct {
		entries []tar.Header
		says    string
	}{
		"a path upwards":         {[]tar.Header{directory, file("d/../../f")}, "which is not below its one top entry"},
		"an absolute path":       {[]tar.Header{file(outside + "/f")}, "which is not below its one top entry"},
		"a second top entry":     {[]tar.Header{directory, file("e")}, "which is not below its one top entry"},
		"a file behind a link":   {[]tar.Header{directory, link("d/l", outside, tar.TypeSymlink), file("d/l/f")}, "path escapes from parent"},
		"a hard link to outside": {[]tar.Header{directory, link("d/l", outside+"/f", tar.TypeLink)}, "which is not below its one top entry"},
		"a device":               {[]tar.Header{directory, {Name: "d/null", Typeflag: tar.TypeChar, Mode: 0o666}}, "d/null is no file, directory or link"},
		"nothing":                {nil, "the archive of the deployment is empty"},
	} {
		var data bytes.Buffer
		archive := tar.NewWriter(&data)
		for _, header := range c.entries {
			if err := archive.WriteHeader(&header); err != nil {
				t.Fatal(err)
			}
			if _, err := archive.Write([]byte("bad")[:header.Size]); err != nil {
				t.Fatal(err)
			}
		}
		if err := archive.Close(); err != nil {
			t.Fatal(err)
		}
		here := temp(t)
		core.plays(scene{root: here, sends: data.Bytes()})
		errs, status := ran(t, plugin, here, "app", ":/d", ".")
		if status != 1 || !strings.Contains(errs, c.says) {
			t.Errorf("%s: status %d, %q", what, status, errs)
		}
		if got := tree(t, here); got != "" {
			t.Errorf("%s left %s", what, got)
		}
	}
	if got := tree(t, outside); got != "f -rw-r--r-- mine" {
		t.Errorf("outside is %s", got)
	}
}

// aHardLinkInTheCopyStaysOne: tar writes the second name of a file as a link to the first.
func aHardLinkInTheCopyStaysOne(t *testing.T, core *fakeCore, plugin pb.CharlyClient) {
	core.plays(scene{root: t.TempDir()})
	write(t, filepath.Join(core.root, "d/a"), "a", 0o644)
	if err := os.Link(filepath.Join(core.root, "d/a"), filepath.Join(core.root, "d/b")); err != nil {
		t.Fatal(err)
	}
	here := temp(t)
	if errs, status := ran(t, plugin, here, "app", ":/d", "."); status != 0 {
		t.Fatalf("status %d, %q", status, errs)
	}
	a, errA := os.Stat(filepath.Join(here, "d/a"))
	b, errB := os.Stat(filepath.Join(here, "d/b"))
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Errorf("the two names are two files: %v, %v", errA, errB)
	}
}

// aDirectoryNobodyEntersIsCopied: a directory that forbids its owner to enter it holds one with a mode of its own.
func aDirectoryNobodyEntersIsCopied(t *testing.T, core *fakeCore, plugin pb.CharlyClient) {
	var data bytes.Buffer
	archive := tar.NewWriter(&data)
	for _, header := range []tar.Header{{Name: "d/", Typeflag: tar.TypeDir, Mode: 0o600}, {Name: "d/e/", Typeflag: tar.TypeDir, Mode: 0o711}} {
		if err := archive.WriteHeader(&header); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	here := temp(t)
	core.plays(scene{root: here, sends: data.Bytes()})
	if errs, status := ran(t, plugin, here, "app", ":/d", "."); status != 0 {
		t.Fatalf("status %d, %q", status, errs)
	}
	outer, err := os.Stat(filepath.Join(here, "d"))
	if err != nil || outer.Mode().Perm() != 0o600 {
		t.Errorf("d is %v, %v", outer.Mode(), err)
	}
	if err := os.Chmod(filepath.Join(here, "d"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := tree(t, here); got != "d drwx------\nd/e drwx--x--x" {
		t.Errorf("here is\n%s", got)
	}
}
