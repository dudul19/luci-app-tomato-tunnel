package rules

func (e *Engine) GeoDirect() bool {
	if e == nil {
		return false
	}
	for _, r := range e.rules {
		if r.Type == TGeoIP && r.Action == Direct {
			return true
		}
	}
	return false
}
