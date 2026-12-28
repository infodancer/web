// Package signintest drives a real browser through what a new person does on a
// site that signs in through webauth: register, verify the emailed address,
// sign out and sign back in.
//
// It runs against a live deployment. It creates a real account, has a real
// email sent, and deletes the account afterwards, whether or not the run
// passed. A site supplies a [Site] and a two-line command:
//
//	func main() { signintest.Main(site) }
//
// Keep that command in a module of its own, so that the browser driver never
// becomes a dependency of the site's server.
package signintest
