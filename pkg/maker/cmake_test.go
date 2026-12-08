/*
 * Copyright (c) 2026 Arm Limited. All rights reserved.
 *
 * SPDX-License-Identifier: Apache-2.0
 */

package maker_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	semver "github.com/Masterminds/semver/v3"
	"github.com/Open-CMSIS-Pack/cbuild2cmake/pkg/maker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCMakeRootsRefreshCache(t *testing.T) {
	cmake, err := exec.LookPath("cmake")
	if err != nil {
		t.Skip("CMake is required to verify root cache updates")
	}
	if _, err := exec.LookPath("ninja"); err != nil {
		t.Skip("Ninja is required to verify root cache updates")
	}

	sourceDir := t.TempDir()
	buildDir := t.TempDir()
	m := maker.Maker{Vars: maker.Vars{SolutionTmpDir: sourceDir}}
	root, err := os.OpenRoot(sourceDir)
	require.NoError(t, err)
	err = root.WriteFile("CMakeLists.txt", []byte("cmake_minimum_required(VERSION 3.27)\nproject(roots NONE)\ninclude(roots.cmake)\n"), 0600)
	require.NoError(t, root.Close())
	require.NoError(t, err)

	for _, revision := range []string{"initial", "updated"} {
		m.EnvVars.PackRoot = filepath.ToSlash(filepath.Join(sourceDir, revision, "pack root"))
		m.EnvVars.CompilerRoot = filepath.ToSlash(filepath.Join(sourceDir, revision, "compiler root"))
		require.NoError(t, m.CMakeCreateRoots(filepath.ToSlash(sourceDir)))

		command := exec.Command(cmake, "-G", "Ninja", "-S", sourceDir, "-B", buildDir)
		output, err := command.CombinedOutput()
		require.NoError(t, err, string(output))

		cache, err := os.ReadFile(filepath.Join(buildDir, "CMakeCache.txt"))
		require.NoError(t, err)
		cacheContent := strings.ReplaceAll(string(cache), "\r\n", "\n")
		assert.Contains(t, cacheContent, "CMSIS_PACK_ROOT:PATH="+m.EnvVars.PackRoot+"\n")
		assert.Contains(t, cacheContent, "CMSIS_COMPILER_ROOT:PATH="+m.EnvVars.CompilerRoot+"\n")
	}
}

func TestCMakeVersionNotice(t *testing.T) {
	for _, imageOnly := range []bool{false, true} {
		name := "super"
		if imageOnly {
			name = "image-only"
		}
		t.Run(name, func(t *testing.T) {
			m := maker.Maker{Vars: maker.Vars{SolutionTmpDir: t.TempDir(), SolutionName: "version-notice"}}
			if imageOnly {
				require.NoError(t, m.CreateCMakeListsImageOnly())
			} else {
				require.NoError(t, m.CreateSuperCMakeLists())
			}
			content, err := os.ReadFile(filepath.Join(m.SolutionTmpDir, "CMakeLists.txt"))
			require.NoError(t, err)
			header, _, found := strings.Cut(string(content), "endif()")
			require.True(t, found)
			require.Contains(t, header, "cmake_minimum_required(VERSION 3.27)")
			require.Contains(t, header, `if(CMAKE_VERSION VERSION_LESS "4.2.1")`)
			require.Contains(t, header, `message(NOTICE "CMake 4.2.1 or newer is recommended for CMSIS-Toolbox. You are using CMake ${CMAKE_VERSION}.")`)

			cmake, err := exec.LookPath("cmake")
			if err != nil {
				t.Skip("CMake is required to execute the generated version check")
			}
			for _, version := range []string{"3.27.0", "4.2.0", "4.2.1", "4.3.0"} {
				t.Run(version, func(t *testing.T) {
					scriptDir := t.TempDir()
					root, err := os.OpenRoot(scriptDir)
					require.NoError(t, err)
					err = root.WriteFile("version.cmake", []byte("set(CMAKE_VERSION "+version+")\n"+header+"endif()\n"), 0600)
					require.NoError(t, root.Close())
					require.NoError(t, err)
					command := exec.Command(cmake, "-P", "version.cmake")
					command.Dir = scriptDir
					output, err := command.CombinedOutput()
					require.NoError(t, err, string(output))
					if version == "3.27.0" || version == "4.2.0" {
						assert.Equal(t, "CMake 4.2.1 or newer is recommended for CMSIS-Toolbox. You are using CMake "+version+".", strings.TrimSpace(string(output)))
					} else {
						assert.Empty(t, string(output))
					}
				})
			}
		})
	}
}

func TestNativeCMake(t *testing.T) {
	var m maker.Maker
	m.Params.InputFile = testRoot + "/data/solutions/cmake-support/solution.cbuild-idx.yml"
	require.NoError(t, m.GenerateCMakeLists())

	configured, err := os.ReadFile(testRoot + "/data/solutions/cmake-support/tmp/CM0/default/core0.Debug+CM0/CMakeLists.txt")
	require.NoError(t, err)
	assert.Contains(t, string(configured), `set(OUT_DIR "${SOLUTION_ROOT}/out/core0/CM0/Debug")`)
	assert.Contains(t, string(configured), `set(CMAKE_GENERATOR_NATIVE "Ninja Multi-Config")`)
	assert.Contains(t, string(configured), "set(CMAKE_CONFIGURE_OPTIONS\n  -DCMAKE_EXPORT_COMPILE_COMMANDS=ON\n  -DCMAKE_BUILD_TYPE=Debug\n)")
	assert.Contains(t, string(configured), `COMMAND ${CMAKE_COMMAND} -S "${CMAKE_SOURCE_DIR_NATIVE}" -B "${OUT_DIR}" -G "${CMAKE_GENERATOR_NATIVE}" ${CMAKE_CONFIGURE_OPTIONS}`)
	assert.Contains(t, string(configured), `COMMAND ${CMAKE_COMMAND} --build "${OUT_DIR}" --target "core0-target"`)

	minimal, err := os.ReadFile(testRoot + "/data/solutions/cmake-support/tmp/CM0/default/explicit-core1.Debug+CM0/CMakeLists.txt")
	require.NoError(t, err)
	assert.Contains(t, string(minimal), `set(CMAKE_GENERATOR_NATIVE "Ninja")`)
	assert.Contains(t, string(minimal), `COMMAND ${CMAKE_COMMAND} --build "${OUT_DIR}"`)
	assert.NotContains(t, string(minimal), `--target`)

	super, err := os.ReadFile(testRoot + "/data/solutions/cmake-support/tmp/CM0/default/CMakeLists.txt")
	require.NoError(t, err)
	assert.Contains(t, string(super), "if(NATIVE_CMAKE_CONTEXT)\n    set(NATIVE_CMAKE_TARGET \"--target cmake\")\n  endif()")
	assert.NotContains(t, string(super), "set(NATIVE_CMAKE_TARGET \"\")")
	assert.Contains(t, string(super), "set(OUTPUTS_1\n  \"${SOLUTION_ROOT}/out/core0/CM0/Debug/build/core0.elf\"\n)")
}

func TestNativeCMakePreset(t *testing.T) {
	solutionDir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	root, err := os.OpenRoot(solutionDir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, root.Close()) })
	t.Setenv("CMSIS_PACK_ROOT", filepath.Join(solutionDir, "pack root"))
	require.NoError(t, root.MkdirAll("pack root/Vendor", 0755))
	require.NoError(t, root.WriteFile("pack root/Vendor/toolchain.cmake", []byte("set(TOOLCHAIN_LOADED ON)\n"), 0600))
	require.NoError(t, root.WriteFile("solution.cbuild-idx.yml", []byte(`build-idx:
  csolution: solution.csolution.yml
  cbuilds:
    - cbuild: app.cbuild.yml
      cmake: true
`), 0600))
	require.NoError(t, root.WriteFile("app.cbuild.yml", []byte(`build:
  context: app.Debug+Host
  cmake:
    source: native source
    generator: Ninja
    configure:
      - '-DPRESET_MESSAGE=say "hello world" from C:\SDK ${literal} ${SOLUTION_ROOT} ${CMSIS_COMPILER_ROOT}'
      - '-DCMAKE_TOOLCHAIN_FILE=${CMSIS_PACK_ROOT}/Vendor/toolchain.cmake'
    target: firmware
    preset:
      configure: configure-debug
      build: build-debug
      binary-dir: native source/preset output
    images:
      - image: firmware.elf
        type: elf
`), 0600))

	var m maker.Maker
	m.Params.InputFile = filepath.ToSlash(filepath.Join(solutionDir, "solution.cbuild-idx.yml"))
	require.NoError(t, m.GenerateCMakeLists())
	require.Len(t, m.SelectedToolchainVersion, 1)
	assert.Nil(t, m.SelectedToolchainVersion[0])
	assert.Empty(t, m.ToolchainConfigs)

	wrapper, err := root.ReadFile("tmp/app.Debug+Host/CMakeLists.txt")
	require.NoError(t, err)
	assert.Contains(t, string(wrapper), `COMMAND ${CMAKE_COMMAND} --preset "configure-debug" -G "Ninja" `+
		`"-DPRESET_MESSAGE=say \"hello world\" from C:\\SDK \${literal} ${SOLUTION_ROOT} ${CMSIS_COMPILER_ROOT}" `+
		`"-DCMAKE_TOOLCHAIN_FILE=${CMSIS_PACK_ROOT}/Vendor/toolchain.cmake" -DCMAKE_EXPORT_COMPILE_COMMANDS=ON`)
	assert.Contains(t, string(wrapper), `COMMAND ${CMAKE_COMMAND} --build --preset "build-debug" --target "firmware"`)
	assert.Equal(t, 2, strings.Count(string(wrapper), `WORKING_DIRECTORY "${SOLUTION_ROOT}/native source"`))
	assert.Equal(t, 2, strings.Count(string(wrapper), "  VERBATIM\n"))

	for _, tool := range []string{"cmake", "ninja"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required to run the generated CMake project: %v", tool, err)
		}
	}
	require.NoError(t, root.Mkdir("native source", 0755))
	require.NoError(t, root.WriteFile("native source/CMakePresets.json", []byte(`{
  "version": 3,
  "configurePresets": [{
    "name": "configure-debug",
    "generator": "Ninja",
    "binaryDir": "${sourceDir}/preset output",
    "cacheVariables": {"CMAKE_EXPORT_COMPILE_COMMANDS": "OFF"}
  }],
  "buildPresets": [{
    "name": "build-debug",
    "configurePreset": "configure-debug",
    "targets": ["unused"]
  }]
}
`), 0600))
	require.NoError(t, root.WriteFile("native source/CMakeLists.txt", []byte(`cmake_minimum_required(VERSION 3.27)
project(native NONE)
file(WRITE "${CMAKE_CURRENT_BINARY_DIR}/options.txt" "${PRESET_MESSAGE}\n${CMAKE_EXPORT_COMPILE_COMMANDS}\n${TOOLCHAIN_LOADED}")
add_custom_target(firmware COMMAND ${CMAKE_COMMAND} -E touch firmware.elf)
`), 0600))

	configure := exec.Command("cmake", "-G", "Ninja", "-S", "tmp", "-B", "build")
	configure.Dir = solutionDir
	output, err := configure.CombinedOutput()
	require.NoError(t, err, "%s", output)
	build := exec.Command("cmake", "--build", "build")
	build.Dir = solutionDir
	output, err = build.CombinedOutput()
	require.NoError(t, err, "%s", output)
	assert.FileExists(t, filepath.Join(solutionDir, "native source", "preset output", "firmware.elf"))
	options, err := root.ReadFile("native source/preset output/options.txt")
	require.NoError(t, err)
	assert.Equal(t, `say "hello world" from C:\SDK ${literal} `+m.SolutionRoot+" "+m.EnvVars.CompilerRoot+"\nON\nON",
		strings.ReplaceAll(string(options), "\r\n", "\n"))
}

func TestSuperCMakeListsWithMixedContexts(t *testing.T) {
	solutionDir := filepath.ToSlash(t.TempDir())
	m := maker.Maker{Vars: maker.Vars{SolutionRoot: solutionDir, SolutionTmpDir: solutionDir}}
	compilerRoot := t.TempDir()
	m.EnvVars.CompilerRoot = filepath.ToSlash(compilerRoot)
	require.NoError(t, os.WriteFile(filepath.Join(compilerRoot, "MIXEDTEST.1.0.0.cmake"), nil, 0600))
	t.Setenv("MIXEDTEST_TOOLCHAIN_1_0_0", compilerRoot)

	firstPreset := maker.Cbuild{BaseDir: solutionDir, SolutionRoot: solutionDir, NativeCMakeContext: true}
	firstPreset.BuildDescType.Context = "native-first"
	firstPreset.BuildDescType.CMake.Preset = &maker.NativeCMakePreset{ResolvedBinaryDir: "preset output"}
	absoluteImage := solutionDir + "/firmware $signed.hex"
	firstPreset.BuildDescType.CMake.Images = []maker.NativeCMakeImage{
		{Image: "images/../firmware.elf", Type: "elf"},
		{Image: absoluteImage, Type: "hex"},
	}
	secondPreset := firstPreset
	secondPreset.BuildDescType.Context = "native-second"
	secondPreset.BuildDescType.CMake.Images = []maker.NativeCMakeImage{
		{Image: solutionDir + "/preset output/firmware.elf", Type: "elf"},
	}
	west := maker.Cbuild{BaseDir: solutionDir, SolutionRoot: solutionDir, WestContext: true}
	west.BuildDescType.Context = "west"
	west.BuildDescType.Compiler = "MIXEDTEST"
	m.Cbuilds = []maker.Cbuild{firstPreset, west, secondPreset}

	require.NoError(t, m.ProcessToolchain())
	require.Len(t, m.SelectedToolchainVersion, 3)
	assert.Nil(t, m.SelectedToolchainVersion[0])
	assert.Equal(t, semver.MustParse("1.0.0"), m.SelectedToolchainVersion[1])
	assert.Nil(t, m.SelectedToolchainVersion[2])
	require.NoError(t, m.CreateSuperCMakeLists())
	content, err := os.ReadFile(filepath.Join(solutionDir, "CMakeLists.txt"))
	require.NoError(t, err)
	super := string(content)
	assert.Contains(t, super, "set(COMPILERS\n  \"selected by CMake preset\"\n  \"MIXEDTEST V1.0.0\"\n  \"selected by CMake preset\"\n)")
	assert.Contains(t, super, "set(WEST_CONTEXTS\n  \"false\"\n  \"true\"\n  \"false\"\n)")
	assert.Contains(t, super, "set(NATIVE_CMAKE_CONTEXTS\n  \"true\"\n  \"false\"\n  \"true\"\n)")
	assert.Contains(t, super, "set(WEST_TARGET)\n  list(GET WEST_CONTEXTS ${INDEX} WEST_CONTEXT)")
	assert.Contains(t, super, "set(NATIVE_CMAKE_TARGET)\n  list(GET NATIVE_CMAKE_CONTEXTS ${INDEX} NATIVE_CMAKE_CONTEXT)")
	assert.Contains(t, super, "set(OUTPUTS_1\n  \"${SOLUTION_ROOT}/preset output/firmware.elf\"\n  \""+solutionDir+"/firmware \\$signed.hex\"\n)")
	assert.Contains(t, super, "set(OUTPUTS_3\n)")
}

func TestSuperCMakeListsRejectsCbuildOnDifferentVolume(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("filepath.Rel only rejects different volumes on Windows")
	}

	solutionRoot := t.TempDir()
	solutionVolume := filepath.VolumeName(solutionRoot)
	otherVolume := "C:"
	if solutionVolume == otherVolume {
		otherVolume = "D:"
	}

	version := semver.MustParse("1.0.0")
	m := maker.Maker{}
	m.SolutionRoot = solutionRoot
	m.SolutionTmpDir = t.TempDir()
	m.Cbuilds = []maker.Cbuild{{BaseDir: filepath.Join(otherVolume+`\`, "context")}}
	m.SelectedToolchainVersion = []*semver.Version{version}
	m.RegisteredToolchains = map[*semver.Version]maker.Toolchain{
		version: {Name: "GCC"},
	}

	err := m.CreateSuperCMakeLists()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Rel:")
}
