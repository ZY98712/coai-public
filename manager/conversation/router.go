package conversation

import "github.com/gin-gonic/gin"

func Register(app *gin.RouterGroup) {
	router := app.Group("/conversation")
	{
		router.GET("/list", ListAPI)
		router.GET("/load", LoadAPI)
		router.GET("/media/:user/:conversation/:file", MediaAPI)
		router.POST("/rename", RenameAPI)
		router.POST("/pin", PinAPI)      // 19.80
		router.GET("/export", ExportAPI) // 19.80
		// auto-delete of old conversations (19.105)
		router.GET("/retention", RetentionAPI)
		router.POST("/retention", RetentionAPI)
		// deleting is POST only (19.101): a GET could be made by a link or a
		// video tag in a message, with the viewer's login
		router.POST("/delete", DeleteAPI)
		router.POST("/clean", CleanAPI)

		// share
		router.POST("/share", ShareAPI)
		router.GET("/view", ViewAPI)
		router.GET("/share/list", ListSharingAPI)
		router.POST("/share/delete", DeleteSharingAPI)

		router.GET("/mask/view", LoadMaskAPI)
		router.POST("/mask/save", SaveMaskAPI)
		router.POST("/mask/delete", DeleteMaskAPI)
	}

	// pictures kept as files (19.79); admin only (the /admin paths)
	app.GET("/admin/media", MediaAdminAPI)
	app.POST("/admin/media/config", MediaConfigAPI)
	app.POST("/admin/media/migrate", MediaMigrateAPI)
	app.POST("/admin/media/backup/delete", MediaBackupDeleteAPI)
}
