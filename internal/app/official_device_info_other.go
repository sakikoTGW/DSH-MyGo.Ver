//go:build !windows

package app

// This client targets Windows. Other test platforms still report the known
// platform and application architecture, omitting unavailable optional fields.
func nativeFeedbackDeviceDescription() feedbackDeviceDescription {
	return feedbackDeviceDescription{}
}
