package domain

import (
	"testing"
)

func TestSection_String(t *testing.T) {
	if SectionContainers.String() != "Containers" {
		t.Error("Expected SectionContainers.String() to return 'Containers'")
	}
	if SectionImages.String() != "Images" {
		t.Error("Expected SectionImages.String() to return 'Images'")
	}
	if SectionNetworks.String() != "Networks" {
		t.Error("Expected SectionNetworks.String() to return 'Networks'")
	}
	if SectionVolumes.String() != "Volumes" {
		t.Error("Expected SectionVolumes.String() to return 'Volumes'")
	}
	if SectionCompose.String() != "Compose Stacks" {
		t.Error("Expected SectionCompose.String() to return 'Compose Stacks'")
	}
	if SectionSystem.String() != "System Overview" {
		t.Error("Expected SectionSystem.String() to return 'System Overview'")
	}
}

func TestFocusArea_String(t *testing.T) {
	// FocusArea doesn't have a String() method, skipping
}

func TestContainerTab_String(t *testing.T) {
	if TabDetails.String() != "Details" {
		t.Error("Expected TabDetails.String() to return 'Details'")
	}
	if TabLogs.String() != "Logs" {
		t.Error("Expected TabLogs.String() to return 'Logs'")
	}
	if TabTop.String() != "Top" {
		t.Error("Expected TabTop.String() to return 'Top'")
	}
	if TabFiles.String() != "Files" {
		t.Error("Expected TabFiles.String() to return 'Files'")
	}
	if TabEnv.String() != "Env" {
		t.Error("Expected TabEnv.String() to return 'Env'")
	}
}

func TestModalType_String(t *testing.T) {
	// ModalType doesn't have a String() method, skipping
}

func TestActionType_String(t *testing.T) {
	// ActionType doesn't have a String() method, skipping
}
