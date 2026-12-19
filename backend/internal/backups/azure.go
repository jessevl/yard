// @file azure.go
// @description Azure Blob Storage as a backup destination: the strict checks of its fields, the restic repository string and environment, and the words for what Azure answers. restic's own Azure backend does the work; nothing here talks to Azure.
// Used by: destinations.go (validate, repoOf, connect), restic.go (classify, PlainFor).
//
// Everything a person types becomes an argument or an environment value of restic, so each field is checked against
// the shape Azure itself allows before it gets that far. The key or SAS token travels only in the environment
// (AZURE_ACCOUNT_KEY or AZURE_ACCOUNT_SAS), exactly like the S3 secret: never in argv, never in a log.
//
// The Archive access tier is not offered and restic is never told a tier (`-o azure.access-tier` is not set): restic
// cannot read a blob back from Archive, so the account's own default tier is used.
package backups

import (
	"encoding/base64"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// AzureDefaultSuffix is the endpoint suffix of Azure's public cloud; restic uses it when none is set.
const AzureDefaultSuffix = "core.windows.net"

// azureKnownSuffixes are the endpoint suffixes of Microsoft's own clouds for blob storage: the public cloud, Azure China
// and Azure Government. Any other suffix sends the account key or SAS token to a host Microsoft does not run, so it is
// accepted only with an explicit confirmation (DestConfig.CustomEndpoint).
var azureKnownSuffixes = []string{AzureDefaultSuffix, "core.chinacloudapi.cn", "core.usgovcloudapi.net"}

// Which credential an Azure destination uses (DestConfig.Auth).
const (
	AzureAuthKey = "key"
	AzureAuthSAS = "sas"
)

var (
	azureAccountRe   = regexp.MustCompile(`^[a-z0-9]{3,24}$`)
	azureContainerRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	azureFolderPart  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\-]*$`)
	azureSuffixRe    = regexp.MustCompile(`^[a-z0-9]([a-z0-9\-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9\-]*[a-z0-9])?)+$`)
	azureSASRe       = regexp.MustCompile(`^[A-Za-z0-9%=&._~+:/*\-]+$`)
)

// azureNormalise checks the non-secret fields of an Azure destination and returns them cleaned. Auth is set by the
// caller from the credentials.
func azureNormalise(c DestConfig) (DestConfig, error) {
	account := strings.TrimSpace(c.Account)
	if !azureAccountRe.MatchString(account) {
		return c, invalid("The storage account name has 3 to 24 lower-case letters and digits, for example myhomebackup.")
	}
	container := strings.TrimSpace(c.Container)
	if len(container) < 3 || len(container) > 63 || !azureContainerRe.MatchString(container) {
		return c, invalid("The container name has 3 to 63 lower-case letters, digits and single hyphens, for example yard-backup.")
	}
	folder, err := azureFolder(c.Folder)
	if err != nil {
		return c, err
	}
	suffix := strings.ToLower(strings.TrimSpace(c.EndpointSuffix))
	if suffix == AzureDefaultSuffix {
		suffix = ""
	}
	if suffix != "" && !azureSuffixOK(suffix) {
		return c, invalid("The endpoint suffix is the cloud's domain, for example core.chinacloudapi.cn.")
	}
	custom := false
	if suffix != "" && !slices.Contains(azureKnownSuffixes, suffix) {
		if !c.CustomEndpoint {
			return c, invalid("The endpoint suffix %s is not one of Azure's (core.windows.net, core.chinacloudapi.cn, core.usgovcloudapi.net). Your account key or SAS token would be sent to it. If it is an Azure Stack or an emulator you run, confirm it as a custom endpoint.", suffix)
		}
		custom = true
	}
	return DestConfig{Account: account, Container: container, Folder: folder, EndpointSuffix: suffix, CustomEndpoint: custom, Auth: c.Auth}, nil
}

// azureFolder is a clean relative path inside the container: names of letters, digits, dot, underscore and hyphen
// separated by single slashes, no "..", no leading dot-only names.
func azureFolder(f string) (string, error) {
	f = strings.Trim(strings.TrimSpace(f), "/")
	if f == "" {
		return "", nil
	}
	bad := invalid("The folder inside the container is a path like yard/home: letters, digits, dot, hyphen and underscore, with no spaces.")
	if len(f) > 200 {
		return "", bad
	}
	for _, p := range strings.Split(f, "/") {
		if p == "." || p == ".." || !azureFolderPart.MatchString(p) {
			return "", bad
		}
	}
	return f, nil
}

// azureSuffixOK accepts a domain such as core.windows.net, with an optional :port (Azure Stack and emulators).
func azureSuffixOK(s string) bool {
	host := s
	if h, port, ok := strings.Cut(s, ":"); ok {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
			return false
		}
		host = h
	}
	return len(host) <= 100 && azureSuffixRe.MatchString(host)
}

// azureKeyOK: the account key is base64 (Azure's are 64 bytes, 88 characters).
func azureKeyOK(k string) bool {
	// The decoder skips line breaks, which would let one through into the environment.
	if len(k) > 200 || strings.ContainsAny(k, " \t\r\n\x00") {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(k)
	return err == nil && len(b) >= 16 && len(b) <= 128
}

// azureSASClean returns the SAS token as a bare query string (no leading "?") or says what is wrong with it.
func azureSASClean(s string) (string, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "?")
	bad := invalid("The SAS token is the query string that starts with sv= (the part after the ? of a SAS URL), without spaces.")
	if s == "" || len(s) > 2500 || strings.Contains(s, "://") || !azureSASRe.MatchString(s) {
		return "", bad
	}
	q, err := url.ParseQuery(s)
	if err != nil || q.Get("sig") == "" || q.Get("sv") == "" {
		return "", bad
	}
	return s, nil
}

// azureCredentials checks the credentials of an Azure destination: exactly one of the account key and the SAS
// token. When none is given, required says whether that is an error (a new destination) or means "keep the stored".
func azureCredentials(cr Credentials, required bool) (Credentials, string, error) {
	key, sas := strings.TrimSpace(cr.AccountKey), strings.TrimSpace(cr.SasToken)
	switch {
	case key == "" && sas == "":
		if required {
			return Credentials{}, "", invalid("Enter the account key, or choose a SAS token and paste it.")
		}
		return Credentials{}, "", nil
	case key != "" && sas != "":
		return Credentials{}, "", invalid("Use either the account key or a SAS token, not both.")
	case key != "":
		if !azureKeyOK(key) {
			return Credentials{}, "", invalid("The account key does not look right. Copy it whole from the Azure portal (Access keys).")
		}
		return Credentials{AccountKey: key}, AzureAuthKey, nil
	}
	clean, err := azureSASClean(sas)
	if err != nil {
		return Credentials{}, "", err
	}
	return Credentials{SasToken: clean}, AzureAuthSAS, nil
}

// azureRepo is restic's repository string for the destination: azure:<container>:/<folder>.
func azureRepo(c DestConfig) string {
	return "azure:" + c.Container + ":/" + c.Folder
}

// azureEnv is restic's environment for the destination. The key or the token is in here and nowhere else. Exactly one of
// them is set, so restic never falls back to the host's ambient Azure identity.
func azureEnv(c DestConfig, cr Credentials) []string {
	env := []string{"AZURE_ACCOUNT_NAME=" + c.Account}
	if cr.AccountKey != "" {
		env = append(env, "AZURE_ACCOUNT_KEY="+cr.AccountKey)
	} else {
		env = append(env, "AZURE_ACCOUNT_SAS="+cr.SasToken)
	}
	if c.EndpointSuffix != "" {
		env = append(env, "AZURE_ENDPOINT_SUFFIX="+c.EndpointSuffix)
	}
	return env
}

// describeAzure is the short address for lists: account/container/folder.
func describeAzure(c DestConfig) string {
	s := c.Account + "/" + c.Container
	if c.Folder != "" {
		s += "/" + c.Folder
	}
	return s
}

// Off-site is every destination that is not a disk or folder on this box.
func offsite(kind string) bool { return kind == KindS3 || kind == KindSFTP || kind == KindAzure }
