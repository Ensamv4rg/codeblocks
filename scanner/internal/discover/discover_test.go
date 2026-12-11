package discover

import "testing"

func TestGeneratedCodeIsSkipped(t *testing.T) {
	for rel, want := range map[string]bool{
		"Migrations/20240101120000_AddOrders.cs":          true,
		"Migrations/20240101120000_AddOrders.Designer.cs": true,
		"Migrations/AppDbContextModelSnapshot.cs":         true,
		"Api/obj/Views.g.cs":                              true,
		"Forms/MainForm.Designer.cs":                      true,
		"proto/orders.pb.go":                              true,
		"lib/models/user.g.dart":                          true,
		"lib/models/user.freezed.dart":                    true,
		"Services/OrderService.cs":                        false,
		"Migrations/README.cs":                            false, // not a timestamped migration
		"Reports/20240101120000_Report.cs":                false, // not under Migrations/
		"src/migrations/0001_initial.py":                  false, // Django migrations are hand-editable Python
	} {
		if got := isGenerated(rel); got != want {
			t.Errorf("isGenerated(%q) = %v, want %v", rel, got, want)
		}
	}
}
