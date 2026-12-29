//go:build !windows

package app

// Remain memory-only on hosts without the Windows account protector.
func pocketDailyCrypt(input, scope []byte, protect bool) ([]byte, error) {
	return nil, errPocketDailyStore
}
