package addition

import (
	"chat/addition/article"
	"chat/addition/generation"
	"chat/addition/ppt"
	"github.com/gin-gonic/gin"
)

func Register(app *gin.RouterGroup) {
	{
		// 19.101: /card (an old GitHub README card) is gone: nothing used it,
		// it needed no login, and it ran a web search for anyone

		app.GET("/generation/create", generation.GenerateAPI)
		app.GET("/generation/download/tar", generation.ProjectTarDownloadAPI)
		app.GET("/generation/download/zip", generation.ProjectZipDownloadAPI)

		app.GET("/article/create", article.GenerateAPI)
		app.GET("/article/download/tar", article.ProjectTarDownloadAPI)
		app.GET("/article/download/zip", article.ProjectZipDownloadAPI)

		app.POST("/ppt/outline", ppt.OutlineAPI)
	}
}
