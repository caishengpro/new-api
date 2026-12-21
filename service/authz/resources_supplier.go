package authz

const ResourceSupplier = "supplier"

const (
	SupplierActionRead   = "read"
	SupplierActionReview = "review"
	SupplierActionBind   = "bind"
)

var (
	SupplierRead   = Permission{Resource: ResourceSupplier, Action: SupplierActionRead}
	SupplierReview = Permission{Resource: ResourceSupplier, Action: SupplierActionReview}
	SupplierBind   = Permission{Resource: ResourceSupplier, Action: SupplierActionBind}
)

func init() {
	RegisterResource(ResourceDefinition{
		Resource: ResourceSupplier,
		LabelKey: "Supplier Account Pool",
		Actions: []ActionDefinition{
			{
				Action:         SupplierActionRead,
				LabelKey:       "Read supplier accounts",
				DescriptionKey: "View supplier-submitted accounts and import batches.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         SupplierActionReview,
				LabelKey:       "Review supplier accounts",
				DescriptionKey: "Approve or reject supplier-submitted accounts.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         SupplierActionBind,
				LabelKey:       "Bind supplier accounts",
				DescriptionKey: "Bind approved accounts to relay channels and issue supplier tokens.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
		},
	})
}
