package generation

import (
	"chat/utils"
	"fmt"
)

func GetFolder(hash string) string {
	return fmt.Sprintf("storage/generation/data/%s", hash)
}

func GetFolderByHash(model string, prompt string) (string, string) {
	// a random name: the download link is the only key to the files
	hash := utils.RandomHex(16)
	return hash, GetFolder(hash)
}

func GenerateProject(path string, instance ProjectResult) bool {
	for name, data := range instance.Result {
		// the names come from the model: keep them inside the project folder
		name = utils.SafeRelativePath(name)
		if name == "" {
			continue
		}
		current := fmt.Sprintf("%s/%s", path, name)
		switch value := data.(type) {
		case string:
			if utils.WriteFile(current, value, true) != nil {
				return false
			}
		case map[string]interface{}:
			GenerateProject(current, ProjectResult{Result: value})
		}
	}
	return true
}
