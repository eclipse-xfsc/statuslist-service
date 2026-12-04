package design

import "goa.design/goa/v3/dsl"

var _ = dsl.API("statuslist", func() {
	dsl.Title("XFSC Status List Service")
	dsl.Description("Status list REST API")

	dsl.Server("statuslist", func() {
		dsl.Host("default", func() {
			dsl.URI("http://localhost:8080")
		})
	})
})

var StatusListResult = dsl.ResultType("application/vnd.xfsc.status-list", func() {
	dsl.TypeName("StatusListResult")

	dsl.Attributes(func() {
		dsl.Attribute("tenantId", dsl.String)
		dsl.Attribute("listId", dsl.Int)
		dsl.Attribute("list", dsl.String)
		dsl.Required("tenantId", "listId", "list")
	})

	dsl.View("default", func() {
		dsl.Attribute("tenantId")
		dsl.Attribute("listId")
		dsl.Attribute("list")
	})
})

var RevokeResult = dsl.ResultType("application/vnd.xfsc.status-list-revoke", func() {
	dsl.TypeName("RevokeResult")

	dsl.Attributes(func() {
		dsl.Attribute("tenantId", dsl.String)
		dsl.Attribute("listId", dsl.Int)
		dsl.Attribute("index", dsl.Int)
		dsl.Attribute("status", dsl.String)
		dsl.Required("tenantId", "listId", "index", "status")
	})

	dsl.View("default", func() {
		dsl.Attribute("tenantId")
		dsl.Attribute("listId")
		dsl.Attribute("index")
		dsl.Attribute("status")
	})
})

var ServiceError = dsl.ResultType("application/vnd.xfsc.error", func() {
	dsl.TypeName("ErrorResult")

	dsl.Attributes(func() {
		dsl.Attribute("message", dsl.String)
		dsl.Attribute("status", dsl.Int)
		dsl.Required("message", "status")
	})

	dsl.View("default", func() {
		dsl.Attribute("message")
		dsl.Attribute("status")
	})
})

var _ = dsl.Service("status", func() {
	dsl.Description("Status list endpoints")

	dsl.Error("bad_request", ServiceError)
	dsl.Error("internal_error", ServiceError)

	dsl.Method("health", func() {
		dsl.Result(dsl.String)

		dsl.HTTP(func() {
			dsl.GET("/health")

			dsl.Response(dsl.StatusOK)
		})
	})

	dsl.Method("getList", func() {
		dsl.Description("Returns a status list as JSON, JWT status list, or StatusList2021 credential depending on Content-Type.")

		dsl.Payload(func() {
			dsl.Attribute("tenantId", dsl.String)
			dsl.Attribute("listId", dsl.Int)
			dsl.Attribute("accept", dsl.String)
			dsl.Attribute("groupId", dsl.String)

			dsl.Required("tenantId", "listId")
		})

		dsl.Result(dsl.Any)

		dsl.HTTP(func() {
			dsl.GET("/v1/tenants/{tenantId}/status/{listId}")

			dsl.Param("tenantId")
			dsl.Param("listId")

			dsl.Header("accept:Accept")
			dsl.Header("groupId:X-Group-Id")

			dsl.Response(dsl.StatusOK)
		})
	})

	dsl.Method("revoke", func() {
		dsl.Description("Revokes a credential by setting the bit at the given index.")

		dsl.Payload(func() {
			dsl.Attribute("tenantId", dsl.String)
			dsl.Attribute("listId", dsl.Int)
			dsl.Attribute("index", dsl.Int)

			dsl.Required("tenantId", "listId", "index")
		})

		dsl.Result(RevokeResult)

		dsl.HTTP(func() {
			dsl.POST("/status/{tenantId}/{listId}/revoke/{index}")

			dsl.Response(dsl.StatusOK)
			dsl.Response("bad_request", dsl.StatusBadRequest)
			dsl.Response("internal_error", dsl.StatusInternalServerError)
		})
	})
})
