//go:build !darwin

package fsbrowser

import "errors"

type unsupportedOpenWithProvider struct{}

func newOpenWithProvider() openWithProvider { return unsupportedOpenWithProvider{} }
func (unsupportedOpenWithProvider) ContentType(string) (string, error) {
	return "", errors.New("Open With is only supported on macOS")
}
func (unsupportedOpenWithProvider) ContentTypeInfo(string) (OpenWithContentTypeInfo, error) {
	return OpenWithContentTypeInfo{FilenameExtensions: []string{}, MIMETypes: []string{}}, errors.New("Open With is only supported on macOS")
}
func (unsupportedOpenWithProvider) ContentTypeForExtension(string) (OpenWithContentTypeInfo, error) {
	return OpenWithContentTypeInfo{FilenameExtensions: []string{}, MIMETypes: []string{}}, errors.New("Open With is only supported on macOS")
}
func (unsupportedOpenWithProvider) Applications(string) ([]nativeOpenWithApplication, string, error) {
	return nil, "", errors.New("Open With is only supported on macOS")
}
func (unsupportedOpenWithProvider) ApplicationsForContentType(string) ([]nativeOpenWithApplication, string, error) {
	return nil, "", errors.New("Open With is only supported on macOS")
}
func (unsupportedOpenWithProvider) Application(string) (nativeOpenWithApplication, bool, error) {
	return nativeOpenWithApplication{}, false, errors.New("Open With is only supported on macOS")
}
func (unsupportedOpenWithProvider) Open(string, nativeOpenWithApplication) error {
	return errors.New("Open With is only supported on macOS")
}
func (unsupportedOpenWithProvider) Choose(string, []nativeOpenWithApplication) (nativeOpenWithChoice, error) {
	return nativeOpenWithChoice{}, errors.New("Open With is only supported on macOS")
}
func (unsupportedOpenWithProvider) ValidateApplication(string) (nativeOpenWithApplication, error) {
	return nativeOpenWithApplication{}, errors.New("Open With is only supported on macOS")
}
