package crystallize

import "testing"

// @feature:skill-name-validation — @s1 kebab-case accepted, @s2 invalid rejected.
func TestValidSkillName(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"mock", true},
		{"mockito-testing", true},
		{"s3-cache", true},
		{"v2", true},
		{"a-b-c-d", true},
		{"", false},
		{"Mock", false},
		{"mock testing", false},
		{"mock-", false},
		{"-mock", false},
		{"mock--testing", false},
		{"mock_testing", false},
		{"mock/testing", false},
		{"..", false},
	}
	for _, tt := range tests {
		if got := ValidSkillName(tt.name); got != tt.want {
			t.Errorf("ValidSkillName(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}
