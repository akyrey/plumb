package keychain

// maxCredentialBytes is the most Windows Credential Manager keeps in one
// item (CRED_MAX_CREDENTIAL_BLOB_SIZE). AWS SSO tokens can be longer.
const maxCredentialBytes = 2560

// Open returns the store for service in Windows Credential Manager.
func Open(service string) Store {
	return split{items: System{Service: service}, max: maxCredentialBytes}
}
