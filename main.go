package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/dgrijalva/jwt-go/v4"
	"golang.org/x/crypto/bcrypt"
)

var db *gorm.DB

type Folder struct {
	ID          uint   `gorm:"primaryKey"`
	Name        string `gorm:"not null"`
	TotalSheets int
	Documents   []Document `gorm:"foreignKey:FolderID"`
}

type Document struct {
	ID          uint   `gorm:"primaryKey"`
	Title       string `gorm:"not null"`
	SheetsCount int
	FolderID    uint
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type User struct {
	ID           uint   `gorm:"primaryKey"`
	Email        string `gorm:"not null;unique"`
	PasswordHash string `gorm:"not null"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type Config struct {
	Database struct {
		Host     string `json:"host"`
		Port     int    `json:"port"`
		User     string `json:"user"`
		Password string `json:"password"`
		DBname   string `json:"dbname"`
	} `json:"database"`
}

func main() {
	config := loadConfig()
	dsn := fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=disable",
		config.Database.Host, config.Database.Port, config.Database.User, config.Database.Password, config.Database.DBname)

	var err error
	db, err = gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		log.Fatalf("Не удалось подключиться к базе данных: %v", err)
	}

	db.AutoMigrate(&Folder{}, &Document{}, &User{})

	router := gin.Default()
	router.POST("/register", registerUser)
	router.POST("/login", loginUser)

	authorized := router.Group("/")
	authorized.Use(authMiddleware())
	{
		authorized.GET("/folders", getFolders)
		authorized.GET("/documents", getDocuments)
		authorized.POST("/documents", createDocument)
		authorized.PUT("/documents/:id", updateDocument)
		authorized.DELETE("/documents/:id", deleteDocument)
	}

	router.Run(":8080")
}

func loadConfig() Config {
	var config Config
	configFile, err := os.Open("config.json")
	if err != nil {
		log.Fatalf("Не удалось открыть config.json: %v", err)
	}
	defer configFile.Close()
	json.NewDecoder(configFile).Decode(&config)
	return config
}

func authMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		tokenString := c.GetHeader("Authorization")
		if tokenString == "" {
			c.JSON(401, gin.H{"error": "Токен авторизации не предоставлен"})
			c.Abort()
			return
		}

		token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
			return []byte("your_secret_key"), nil
		})

		if err != nil || !token.Valid {
			c.JSON(401, gin.H{"error": "Недействительный токен"})
			c.Abort()
			return
		}
		c.Next()
	}
}

func registerUser(c *gin.Context) {
	var user User
	c.ShouldBindJSON(&user)
	hashedPassword, _ := bcrypt.GenerateFromPassword([]byte(user.PasswordHash), bcrypt.DefaultCost)
	user.PasswordHash = string(hashedPassword)
	if err := db.Create(&user).Error; err != nil {
		c.JSON(500, gin.H{"error": "Не удалось зарегистрировать пользователя"})
		return
	}
	c.JSON(201, gin.H{"message": "Пользователь успешно зарегистрирован"})
}

func loginUser(c *gin.Context) {
	var user User
	c.ShouldBindJSON(&user)
	var existingUser User
	db.Where("email = ?", user.Email).First(&existingUser)
	if bcrypt.CompareHashAndPassword([]byte(existingUser.PasswordHash), []byte(user.PasswordHash)) != nil {
		c.JSON(401, gin.H{"error": "Неверный email или пароль"})
		return
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"email": existingUser.Email, "exp": time.Now().Add(time.Hour * 24).Unix()})
	tokenString, _ := token.SignedString([]byte("your_secret_key"))
	c.JSON(200, gin.H{"token": tokenString})
}

func getFolders(c *gin.Context) {
	var folders []Folder
	db.Find(&folders)
	c.JSON(200, folders)
}

func getDocuments(c *gin.Context) {
	var documents []Document
	db.Find(&documents)
	c.JSON(200, documents)
}

func createDocument(c *gin.Context) {
	var newDocument Document
	c.ShouldBindJSON(&newDocument)

	var occupiedSheets int
	db.Model(&Document{}).Where("folder_id = ?", newDocument.FolderID).Select("sum(sheets_count)").Row().Scan(&occupiedSheets)
	if (occupiedSheets + newDocument.SheetsCount) > 480 {
		c.JSON(400, gin.H{"error": "В папке недостаточно места"})
		return
	}
	db.Create(&newDocument)
	c.JSON(201, newDocument)
}

func updateDocument(c *gin.Context) {
	id := c.Param("id")
	var updatedDoc Document
	c.ShouldBindJSON(&updatedDoc)

	var oldDoc Document
	db.First(&oldDoc, id)
	if oldDoc.FolderID != updatedDoc.FolderID {
		var occupiedSheets int
		db.Model(&Document{}).Where("folder_id = ?", updatedDoc.FolderID).Select("sum(sheets_count)").Row().Scan(&occupiedSheets)
		if (occupiedSheets + updatedDoc.SheetsCount) > 480 {
			c.JSON(400, gin.H{"error": "В новой папке недостаточно места"})
			return
		}
	} else {
		var occupiedSheets int
		db.Model(&Document{}).Where("folder_id = ?", oldDoc.FolderID).Select("sum(sheets_count)").Row().Scan(&occupiedSheets)
		newTotalSheets := occupiedSheets - oldDoc.SheetsCount + updatedDoc.SheetsCount
		if newTotalSheets > 480 {
			c.JSON(400, gin.H{"error": "В папке недостаточно места"})
			return
		}
	}
	db.Model(&oldDoc).Updates(updatedDoc)
	c.JSON(200, oldDoc)
}

func deleteDocument(c *gin.Context) {
	id := c.Param("id")
	var document Document
	db.First(&document, id)
	db.Delete(&document)
	c.JSON(200, gin.H{"message": "Документ успешно удален"})
}
