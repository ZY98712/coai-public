package utils

import (
	"chat/globals"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

func ReadConf() {
	viper.SetConfigFile(configFile)

	if !IsFileExist(configFile) {
		fmt.Printf("[service] config.yaml not found, creating one from template: %s\n", configExampleFile)
		if err := CopyFile(configExampleFile, configFile); err != nil {
			fmt.Println(err)
		}
	}

	if err := viper.ReadInConfig(); err != nil {
		panic(err)
	}

	viper.AutomaticEnv()
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	secret := viper.GetString("secret")
	if len(secret) < 32 {
		globals.Warn(fmt.Sprintf("[service] invalid secret length: got %d, expected at least 32 bytes; starting in 10 seconds, please set a stronger `secret` in config or environment; future versions may panic on weak secrets", len(secret)))
		time.Sleep(10 * time.Second)
	}

	if viper.GetBool("insecure_skip_verify") {
		globals.InsecureSkipVerify = true
		globals.Warn("[service] upstream HTTPS certificate checks are off (insecure_skip_verify)")
	}

	if timeout := viper.GetInt("max_timeout"); timeout > 0 {
		globals.HttpMaxTimeout = time.Second * time.Duration(timeout)
		globals.Debug(fmt.Sprintf("[service] http client timeout set to %ds from env", timeout))
	}
}

func NewEngine() *gin.Engine {
	if viper.GetBool("debug") {
		engine := gin.Default()
		UseRealClientIP(engine)
		return engine
	}

	gin.SetMode(gin.ReleaseMode)

	engine := gin.New()
	engine.Use(gin.Recovery())
	// the user's real address for c.ClientIP() (clientip.go)
	UseRealClientIP(engine)
	return engine
}
