package objects

import "testing"

func TestLife(t *testing.T)     { life() }
func TestTwins(t *testing.T)    { twins() }
func TestCopies(t *testing.T)   { copies() }
func TestVariable(t *testing.T) { variable() }
func TestAliases(t *testing.T)  { aliases() }
func TestMaps(t *testing.T)     { maps() }
func TestReuse(t *testing.T)    { reuse() }
func TestHidden(t *testing.T)   { hidden() }
func TestTogether(t *testing.T) { together() }
func TestLinks(t *testing.T)    { links() }
func TestCut(t *testing.T)      { cut() }
func TestRounds(t *testing.T)   { rounds() }
func TestTurns(t *testing.T)    { turns() }
func TestStale(t *testing.T)    { stale() }
func TestKeys(t *testing.T)     { keys() }
func TestShared(t *testing.T)   { shared() }
func TestAlikes(t *testing.T)   { alikes() }
