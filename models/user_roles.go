package models

import (
	"github.com/jinzhu/gorm"
	"strconv"
)

type User_role struct {
	ID     uint   `gorm:"primary_key" json:"id"`
	UserId string `json:"user_id"`
	RoleId uint   `json:"role_id"`
}

func FindRoleByUserId(userId interface{}) User_role {
	var uRole User_role
	DB.Where("user_id = ?", userId).First(&uRole)
	return uRole
}
func createAgentRole(tx *gorm.DB, userID uint) error {
	// import.sql reserves role 2 for ordinary agents.
	const agentRoleID = 2
	return tx.Create(&User_role{UserId: strconv.FormatUint(uint64(userID), 10), RoleId: agentRoleID}).Error
}

func DeleteRoleByUserId(userId interface{}) {
	DB.Where("user_id = ?", userId).Delete(User_role{})
}
