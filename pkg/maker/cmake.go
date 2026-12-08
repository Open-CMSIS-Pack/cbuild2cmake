/*
 * Copyright (c) 2026 Arm Limited. All rights reserved.
 *
 * SPDX-License-Identifier: Apache-2.0
 */

package maker

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/Open-CMSIS-Pack/cbuild2cmake/pkg/utils"
	log "github.com/sirupsen/logrus"
)

func (m *Maker) CreateNativeCMakeLists(index int) error {
	cbuild := &m.Cbuilds[index]
	contextRoot, err := filepath.Rel(m.SolutionRoot, cbuild.BaseDir)
	if err != nil {
		log.Error("derive context root for ", cbuild.BaseDir, " relative to solution root ", m.SolutionRoot, ": ", err)
		return err
	}
	cbuild.ContextRoot = filepath.ToSlash(contextRoot)

	nativeCMake := cbuild.BuildDescType.CMake
	context := strings.ReplaceAll(cbuild.BuildDescType.Context, " ", "_")
	cmakeLists := path.Join(m.SolutionTmpDir, cbuild.BuildDescType.Context, "CMakeLists.txt")
	sourceDir := cbuild.AddRootPrefix(cbuild.ContextRoot, nativeCMake.Source)

	var project, settings, configureStep string
	var buildMessage, buildArgs, buildOptions, verbatim string
	if preset := nativeCMake.Preset; preset != nil {
		project = cmakeArgument(context)
		workingDir := "\n  WORKING_DIRECTORY " + cmakePathArgument(sourceDir)
		verbatim = "\n  VERBATIM"
		configureArgs := "--preset " + cmakeArgument(preset.Configure)
		buildArgs = "--preset " + cmakeArgument(preset.Build)
		if nativeCMake.Generator != "" {
			configureArgs += " -G " + cmakeArgument(nativeCMake.Generator)
		}
		for _, option := range nativeCMake.Configure {
			configureArgs += " " + cmakeConfigureRootUnescaper.Replace(cmakeArgument(option))
		}
		// Keep export enabled so build tooling can list the project's source files.
		configureArgs += " -DCMAKE_EXPORT_COMPILE_COMMANDS=ON"
		configureStep = `
add_custom_target(database
  COMMAND ${CMAKE_COMMAND} ` + configureArgs + workingDir + `
  USES_TERMINAL` + verbatim + `
)
`
		buildOptions = workingDir
	} else {
		project = "${CONTEXT}"
		generator := nativeCMake.Generator
		if generator == "" {
			generator = "Ninja"
		}
		outDir := cbuild.AddRootPrefix(cbuild.ContextRoot, cbuild.BuildDescType.OutputDirs.Outdir)
		settings = `set(CONTEXT ` + context + `)
set(TARGET ${CONTEXT})
set(OUT_DIR "` + outDir + `")
set(CMAKE_SOURCE_DIR_NATIVE "` + sourceDir + `")
set(CMAKE_GENERATOR_NATIVE "` + generator + `")

`
		configureOptions := "\nset(CMAKE_CONFIGURE_OPTIONS\n  -DCMAKE_EXPORT_COMPILE_COMMANDS=ON"
		for _, option := range nativeCMake.Configure {
			configureOptions += "\n  " + option
		}
		configureStep = configureOptions + `
)

# Native CMake setup and compilation database
add_custom_target(database DEPENDS "${OUT_DIR}/CMakeCache.txt")
add_custom_command(
  OUTPUT "${OUT_DIR}/CMakeCache.txt"
  BYPRODUCTS "${OUT_DIR}/compile_commands.json"
  COMMAND ${CMAKE_COMMAND} -E cmake_echo_color --blue " Setup native CMake build directory"
  COMMAND ${CMAKE_COMMAND} -S "${CMAKE_SOURCE_DIR_NATIVE}" -B "${OUT_DIR}" -G "${CMAKE_GENERATOR_NATIVE}" ${CMAKE_CONFIGURE_OPTIONS}
  COMMENT ""
  DEPENDS "${CMAKE_CURRENT_LIST_FILE}"
  USES_TERMINAL
)
`
		buildMessage = `  COMMAND ${CMAKE_COMMAND} -E cmake_echo_color --blue " Run native CMake build"
`
		buildArgs = `"${OUT_DIR}"`
		buildOptions = "\n  COMMENT \"\""
	}
	if nativeCMake.Target != "" {
		buildArgs += " --target " + cmakeArgument(nativeCMake.Target)
	}

	content := `cmake_minimum_required(VERSION 3.27)

# Roots
include("../roots.cmake")

` + settings + `project(` + project + ` LANGUAGES NONE)
` + configureStep + `
# Native CMake build
add_custom_target(cmake
` + buildMessage + `  COMMAND ${CMAKE_COMMAND} --build ` + buildArgs + buildOptions + `
  DEPENDS database
  USES_TERMINAL` + verbatim + `
)
`

	return utils.UpdateFile(cmakeLists, content)
}

func (c *Cbuild) presetImagePaths(base string) []string {
	native := c.BuildDescType.CMake
	binaryDir := c.AddRootPrefix(base, native.Preset.ResolvedBinaryDir)
	images := make([]string, 0, len(native.Images))
	for _, image := range native.Images {
		if filepath.IsAbs(image.Image) {
			images = append(images, image.Image)
		} else {
			images = append(images, strings.TrimSuffix(binaryDir, "/")+"/"+path.Clean(image.Image))
		}
	}
	return images
}

var cmakeArgumentEscaper = strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "$", "\\$")

var cmakeConfigureRootUnescaper = strings.NewReplacer(
	`\${SOLUTION_ROOT}`, `${SOLUTION_ROOT}`,
	`\${CMSIS_PACK_ROOT}`, `${CMSIS_PACK_ROOT}`,
	`\${CMSIS_COMPILER_ROOT}`, `${CMSIS_COMPILER_ROOT}`,
)

func cmakeArgument(value string) string {
	return "\"" + cmakeArgumentEscaper.Replace(value) + "\""
}

func cmakePathArgument(value string) string {
	for _, root := range []string{"${SOLUTION_ROOT}", "${CMSIS_PACK_ROOT}", "${CMSIS_COMPILER_ROOT}"} {
		if value == root || strings.HasPrefix(value, root+"/") {
			return "\"" + root + cmakeArgumentEscaper.Replace(strings.TrimPrefix(value, root)) + "\""
		}
	}
	return cmakeArgument(value)
}
