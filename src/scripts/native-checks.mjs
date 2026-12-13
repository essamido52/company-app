// The one registry of the native UI checks that replaced the retired web page's browser
// coverage. Each id is what native/run_native_checks.py reports into e2e-results.json and
// what docs/requirements.tsv points at, so a requirement row and a real check stay tied
// together. The Python runner reads this list (`node src/scripts/native-checks.mjs --list`)
// instead of keeping its own copy; src/app/reqrefs_test.go resolves e2e ids by reading the
// text of src/scripts/*.mjs, so the ids live here where the whole repo can see them.
// A check marked gap is one whose requirement is not built yet: it still runs and reports
// pass=false so the requirement matrix shows the row UNCOVERED, but it does not fail the gate.
export const NATIVE_CHECKS = [
  { id: 'N-a99-ratings', file: 'test_a99_ratings_native.py', requirement: 'A99' },
  { id: 'N-a103-ctrl-j', file: 'test_a103_ctrl_j_native.py', requirement: 'A103' },
  { id: 'N-a107-provider-guess', file: 'test_a107_provider_guess_native.py', requirement: 'A107' },
  { id: 'N-a109-retry-with-note', file: 'test_a109_retry_with_note_native.py', requirement: 'A109' },
  { id: 'N-a113-feature-cards', file: 'test_feature_cards.py', requirement: 'A113' },
  { id: 'N-a114-every-page-opens', file: 'test_a114_every_page_opens_native.py', requirement: 'A114' },
  { id: 'N-a115-button-feedback', file: 'test_button_feedback.py', requirement: 'A115' },
  { id: 'N-a116-privacy-names-connections', file: 'test_a116_privacy_names_connections_native.py', requirement: 'A116' },
  { id: 'N-a119-project-required', file: 'test_a119_project_required_native.py', requirement: 'A119' },
  // The seven below arrive with the trees in the queue (z207, z209, z210, z211). Until a tree is
  // in the repo the file is missing, so each is marked with the reason and the runner records it
  // as not-yet-run instead of failing the gate; the requirement rows point at them now so the
  // matrix goes to zero uncovered the moment the tree lands.
  { id: 'N-a56-explain-error', file: 'test_a56_explain_error.py', requirement: 'A56', gap: 'the check file arrives with z207' },
  { id: 'N-a96-qr', file: 'test_a96_qr.py', requirement: 'A96', gap: 'the check file arrives with z211' },
  { id: 'N-a102-simple-mode', file: 'test_a102_simple.py', requirement: 'A102', gap: 'the check file arrives with z210' },
  { id: 'N-a105-idle', file: 'test_a105_idle.py', requirement: 'A105', gap: 'the check file arrives with z210' },
  { id: 'N-a111-cap-warning', file: 'test_a111_cap_warning.py', requirement: 'A111', gap: 'the check file arrives with z211' },
  { id: 'N-a112-forgotten', file: 'test_a112_forgotten.py', requirement: 'A112', gap: 'the check file arrives with z209' },
  { id: 'N-a118-degradation', file: 'test_a118_degradation.py', requirement: 'A118', gap: 'the check file arrives with z211' },
];

if (process.argv.includes('--list')) {
  process.stdout.write(JSON.stringify(NATIVE_CHECKS) + '\n');
}
