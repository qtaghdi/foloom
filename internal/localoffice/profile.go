// Package localoffice prepares a private LibreOffice conversion process.
package localoffice

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const conversionProfile = `<?xml version="1.0" encoding="UTF-8"?>
<oor:items xmlns:oor="http://openoffice.org/2001/registry">
  <item oor:path="/org.openoffice.Office.Common/Security/Scripting">
    <prop oor:name="DisableMacrosExecution" oor:op="fuse"><value>true</value></prop>
    <prop oor:name="DisableActiveContent" oor:op="fuse"><value>true</value></prop>
    <prop oor:name="BlockUntrustedRefererLinks" oor:op="fuse"><value>true</value></prop>
  </item>
  <item oor:path="/org.openoffice.Office.Calc/Content/Update">
    <prop oor:name="Link" oor:op="fuse"><value>1</value></prop>
  </item>
</oor:items>`

func PrepareProfile(stage string) error {
	user := filepath.Join(stage, "profile", "user")
	if err := os.MkdirAll(user, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(user, "registrymodifications.xcu"), []byte(conversionProfile), 0o600)
}

func Executable() (string, error) {
	executable, err := exec.LookPath("soffice")
	if err != nil && runtime.GOOS == "darwin" {
		return exec.LookPath("/Applications/LibreOffice.app/Contents/MacOS/soffice")
	}
	return executable, err
}

func ProfileArgument(stage string) string {
	path := filepath.ToSlash(filepath.Join(stage, "profile"))
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	profile := url.URL{Scheme: "file", Path: path}
	return "-env:UserInstallation=" + profile.String()
}
