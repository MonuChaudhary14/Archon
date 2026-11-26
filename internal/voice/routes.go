package voice

import "github.com/gin-gonic/gin"

func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	voiceGroup := rg.Group("/voice")
	{
		voiceGroup.POST("/transcribe", h.Transcribe)
		voiceGroup.POST("/synthesize", h.Synthesize)
	}
}
