// @file export_test.go
// @description Lets the folders tests wait for the background measurements that Kick starts.
package folders

// Wait blocks until the runs started by Kick have ended.
func (s *Service) Wait() { s.bg.Wait() }
